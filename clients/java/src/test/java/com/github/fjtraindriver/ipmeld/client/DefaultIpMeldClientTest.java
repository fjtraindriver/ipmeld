package com.github.fjtraindriver.ipmeld.client;

import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import javax.net.ssl.SSLContext;
import javax.net.ssl.SSLParameters;
import java.io.IOException;
import java.net.Authenticator;
import java.net.CookieHandler;
import java.net.ProxySelector;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpHeaders;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.time.Duration;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.Executor;
import java.util.concurrent.atomic.AtomicInteger;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * Tests run against an in-process fake HttpClient, so they are hermetic:
 * no sockets, no stub server, identical results on any machine.
 */
class DefaultIpMeldClientTest {

    private static final String CN_JSON = """
            {"ip":"223.5.5.5","found":true,"private":false,"country_code":"CN",
             "country":"中国","country_en":"China","region":"浙江省","region_en":"Zhejiang",
             "city":"杭州市","city_en":"Hangzhou","isp":"阿里","asn":37963,
             "organization":"Hangzhou Alibaba Advertising Co.,Ltd.",
             "latitude":30.2742,"longitude":120.155,"source":"ip2region+dbip","conflict":false}
            """;

    private static final String BATCH_JSON = """
            {"results":[
              {"ip":"8.8.8.8","found":true,"private":false,"country_code":"US","country":"美国",
               "country_en":"United States","region":"California","city":"Mountain View",
               "asn":15169,"organization":"Google LLC","latitude":37.422,"longitude":-122.085,
               "source":"dbip","conflict":false},
              {"ip":"bad","found":false,"private":false,"source":"none","conflict":false,"error":"invalid ip"}
            ]}
            """;

    @FunctionalInterface
    interface Responder {
        HttpResponse<String> respond(HttpRequest request) throws IOException;
    }

    static final class FakeHttpClient extends HttpClient {
        final AtomicInteger hits = new AtomicInteger();
        private final Responder responder;

        FakeHttpClient(Responder responder) {
            this.responder = responder;
        }

        @Override
        @SuppressWarnings("unchecked")
        public <T> HttpResponse<T> send(HttpRequest request, HttpResponse.BodyHandler<T> handler) throws IOException {
            hits.incrementAndGet();
            return (HttpResponse<T>) responder.respond(request);
        }

        @Override
        public <T> CompletableFuture<HttpResponse<T>> sendAsync(HttpRequest request, HttpResponse.BodyHandler<T> handler) {
            throw new UnsupportedOperationException();
        }

        @Override
        public <T> CompletableFuture<HttpResponse<T>> sendAsync(HttpRequest request, HttpResponse.BodyHandler<T> handler,
                                                                HttpResponse.PushPromiseHandler<T> pushPromiseHandler) {
            throw new UnsupportedOperationException();
        }

        @Override public Optional<CookieHandler> cookieHandler() { return Optional.empty(); }
        @Override public Optional<Duration> connectTimeout() { return Optional.empty(); }
        @Override public Redirect followRedirects() { return Redirect.NEVER; }
        @Override public Optional<ProxySelector> proxy() { return Optional.empty(); }
        @Override public SSLContext sslContext() { return null; }
        @Override public SSLParameters sslParameters() { return null; }
        @Override public Optional<Authenticator> authenticator() { return Optional.empty(); }
        @Override public Version version() { return Version.HTTP_1_1; }
        @Override public Optional<Executor> executor() { return Optional.empty(); }
    }

    record StubResponse(int status, String body) implements HttpResponse<String> {
        @Override public int statusCode() { return status; }
        @Override public String body() { return body; }
        @Override public HttpRequest request() { return null; }
        @Override public Optional<HttpResponse<String>> previousResponse() { return Optional.empty(); }
        @Override public HttpHeaders headers() { return HttpHeaders.of(Map.of(), (a, b) -> true); }
        @Override public Optional<javax.net.ssl.SSLSession> sslSession() { return Optional.empty(); }
        @Override public URI uri() { return URI.create("http://stub/"); }
        @Override public HttpClient.Version version() { return HttpClient.Version.HTTP_1_1; }
    }

    private IpMeldClient client(FakeHttpClient http) {
        IpMeldProperties properties = new IpMeldProperties();
        properties.setBaseUrl("http://127.0.0.1:8080");
        return new DefaultIpMeldClient(properties, new ObjectMapper(), http);
    }

    @Test
    void parsesMergedResult() {
        IpMeldClient client = client(new FakeHttpClient(req -> new StubResponse(200, CN_JSON)));
        IpLocation loc = client.lookup("223.5.5.5");
        assertThat(loc.found()).isTrue();
        assertThat(loc.countryCode()).isEqualTo("CN");
        assertThat(loc.city()).isEqualTo("杭州市");
        assertThat(loc.isp()).isEqualTo("阿里");
        assertThat(loc.asn()).isEqualTo(37963);
        assertThat(loc.locationText()).isEqualTo("中国 浙江省 杭州市");
    }

    @Test
    void cachesSuccessfulLookups() {
        FakeHttpClient http = new FakeHttpClient(req -> new StubResponse(200, CN_JSON));
        IpMeldClient client = client(http);
        client.lookup("223.5.5.5");
        client.lookup("223.5.5.5");
        assertThat(http.hits).hasValue(1);
    }

    @Test
    void failuresDegradeAndAreNotCached() {
        AtomicInteger calls = new AtomicInteger();
        FakeHttpClient http = new FakeHttpClient(req ->
                calls.incrementAndGet() == 1 ? new StubResponse(500, "{}") : new StubResponse(200, CN_JSON));
        IpMeldClient client = client(http);
        IpLocation first = client.lookup("223.5.5.5");
        assertThat(first.found()).isFalse();
        assertThat(first.source()).isEqualTo("none");
        IpLocation second = client.lookup("223.5.5.5");
        assertThat(second.found()).isTrue();
        assertThat(http.hits).hasValue(2);
    }

    @Test
    void unreachableServiceDegradesWithoutThrowing() {
        IpMeldClient client = client(new FakeHttpClient(req -> {
            throw new IOException("connection refused");
        }));
        IpLocation loc = client.lookup("8.8.8.8");
        assertThat(loc.found()).isFalse();
        assertThat(loc.ip()).isEqualTo("8.8.8.8");
    }

    @Test
    void batchParsesResultsIncludingErrorEntries() {
        IpMeldClient client = client(new FakeHttpClient(req -> new StubResponse(200, BATCH_JSON)));
        List<IpLocation> results = client.lookupBatch(List.of("8.8.8.8", "bad"));
        assertThat(results).hasSize(2);
        assertThat(results.get(0).city()).isEqualTo("Mountain View");
        assertThat(results.get(1).found()).isFalse();
    }
}
