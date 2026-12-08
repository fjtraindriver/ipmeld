package com.github.fjtraindriver.ipmeld.client;

import com.fasterxml.jackson.core.type.TypeReference;
import com.fasterxml.jackson.databind.DeserializationFeature;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.github.benmanes.caffeine.cache.Cache;
import com.github.benmanes.caffeine.cache.Caffeine;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.net.URI;
import java.net.URLEncoder;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicLong;

/**
 * Default {@link IpMeldClient} backed by the JDK HttpClient.
 *
 * <p>Only successful HTTP answers are cached (including legitimate
 * "not found" answers); transport failures are never cached, so the client
 * recovers as soon as the service is back.
 */
public class DefaultIpMeldClient implements IpMeldClient {

    private static final Logger log = LoggerFactory.getLogger(DefaultIpMeldClient.class);
    private static final int BATCH_LIMIT = 1000;
    private static final long WARN_INTERVAL_MS = 30_000;

    private final IpMeldProperties properties;
    private final ObjectMapper objectMapper;
    private final HttpClient httpClient;
    private final Cache<String, IpLocation> cache;
    private final AtomicLong lastWarnAt = new AtomicLong();

    public DefaultIpMeldClient(IpMeldProperties properties, ObjectMapper objectMapper) {
        this(properties, objectMapper, defaultHttpClient(properties));
    }

    /** Visible for testing: allows injecting a stubbed HttpClient. */
    DefaultIpMeldClient(IpMeldProperties properties, ObjectMapper objectMapper, HttpClient httpClient) {
        this.properties = properties;
        this.objectMapper = objectMapper.copy()
                .configure(DeserializationFeature.FAIL_ON_UNKNOWN_PROPERTIES, false);
        this.httpClient = httpClient;
        this.cache = Caffeine.newBuilder()
                .maximumSize(properties.getCache().getMaximumSize())
                .expireAfterWrite(properties.getCache().getTtl())
                .build();
    }

    private static HttpClient defaultHttpClient(IpMeldProperties properties) {
        // ipmeld is an internal service: always connect directly, never via
        // a JVM-wide proxy (http.proxyHost etc.), which would add a hop and
        // break localhost/intranet endpoints.
        return HttpClient.newBuilder()
                .connectTimeout(properties.getConnectTimeout())
                .proxy(HttpClient.Builder.NO_PROXY)
                .build();
    }

    @Override
    public IpLocation lookup(String ip) {
        if (ip == null || ip.isBlank()) {
            return IpLocation.unknown(ip);
        }
        IpLocation cached = cache.getIfPresent(ip);
        if (cached != null) {
            return cached;
        }
        IpLocation result = fetchOne(ip);
        if (result == null) {
            return IpLocation.unknown(ip);
        }
        cache.put(ip, result);
        return result;
    }

    /** @return the parsed answer, or null on any transport/HTTP failure. */
    private IpLocation fetchOne(String ip) {
        try {
            String url = baseUrl() + "/v1/lookup?ip=" + URLEncoder.encode(ip, StandardCharsets.UTF_8);
            HttpRequest.Builder builder = HttpRequest.newBuilder(URI.create(url))
                    .timeout(properties.getReadTimeout())
                    .GET();
            addToken(builder);
            HttpResponse<String> response = httpClient.send(builder.build(),
                    HttpResponse.BodyHandlers.ofString(StandardCharsets.UTF_8));
            if (response.statusCode() != 200) {
                warnThrottled("ipmeld lookup for {} returned HTTP {}", ip, response.statusCode());
                return null;
            }
            return objectMapper.readValue(response.body(), IpLocation.class);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            warnThrottled("ipmeld lookup for {} interrupted", ip);
            return null;
        } catch (Exception e) {
            warnThrottled("ipmeld lookup for {} failed: {}", ip, e.toString());
            return null;
        }
    }

    @Override
    public List<IpLocation> lookupBatch(List<String> ips) {
        if (ips == null || ips.isEmpty()) {
            return List.of();
        }
        List<IpLocation> out = new ArrayList<>(ips.size());
        for (int from = 0; from < ips.size(); from += BATCH_LIMIT) {
            List<String> chunk = ips.subList(from, Math.min(from + BATCH_LIMIT, ips.size()));
            out.addAll(fetchBatch(chunk));
        }
        return out;
    }

    private List<IpLocation> fetchBatch(List<String> chunk) {
        try {
            String body = objectMapper.writeValueAsString(Map.of("ips", chunk));
            HttpRequest.Builder builder = HttpRequest.newBuilder(URI.create(baseUrl() + "/v1/batch"))
                    .timeout(properties.getReadTimeout().multipliedBy(10))
                    .header("Content-Type", "application/json")
                    .POST(HttpRequest.BodyPublishers.ofString(body, StandardCharsets.UTF_8));
            addToken(builder);
            HttpResponse<String> response = httpClient.send(builder.build(),
                    HttpResponse.BodyHandlers.ofString(StandardCharsets.UTF_8));
            if (response.statusCode() != 200) {
                warnThrottled("ipmeld batch lookup returned HTTP {}", response.statusCode());
                return unknowns(chunk);
            }
            Map<String, List<IpLocation>> parsed =
                    objectMapper.readValue(response.body(), new TypeReference<>() {
                    });
            List<IpLocation> results = parsed.get("results");
            if (results == null || results.size() != chunk.size()) {
                warnThrottled("ipmeld batch lookup returned malformed results");
                return unknowns(chunk);
            }
            return results;
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            warnThrottled("ipmeld batch lookup interrupted");
            return unknowns(chunk);
        } catch (Exception e) {
            warnThrottled("ipmeld batch lookup failed: {}", e.toString());
            return unknowns(chunk);
        }
    }

    private List<IpLocation> unknowns(List<String> ips) {
        List<IpLocation> list = new ArrayList<>(ips.size());
        for (String ip : ips) {
            list.add(IpLocation.unknown(ip));
        }
        return list;
    }

    private void addToken(HttpRequest.Builder builder) {
        String token = properties.getToken();
        if (token != null && !token.isBlank()) {
            builder.header("X-API-Key", token);
        }
    }

    private String baseUrl() {
        String base = properties.getBaseUrl();
        return base.endsWith("/") ? base.substring(0, base.length() - 1) : base;
    }

    /** Degradation warnings are throttled so an outage cannot flood the log. */
    private void warnThrottled(String format, Object... args) {
        long now = System.currentTimeMillis();
        long last = lastWarnAt.get();
        if (now - last >= WARN_INTERVAL_MS && lastWarnAt.compareAndSet(last, now)) {
            log.warn(format, args);
        }
    }
}
