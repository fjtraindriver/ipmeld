package com.github.fjtraindriver.ipmeld.client;

import org.springframework.boot.context.properties.ConfigurationProperties;

import java.time.Duration;

/**
 * Configuration for the ipmeld client, prefix {@code ipmeld}.
 *
 * <pre>
 * ipmeld:
 *   base-url: http://127.0.0.1:8080
 *   token: your-token            # only needed when the service requires it
 * </pre>
 */
@ConfigurationProperties(prefix = "ipmeld")
public class IpMeldProperties {

    /**
     * Set to false to use a no-op client instead: lookups always return
     * "unknown" and no requests are made. The bean still exists, so
     * injection points need no changes (handy for local development).
     */
    private boolean enabled = true;

    /** Base URL of the ipmeld service, without a trailing slash. */
    private String baseUrl = "http://127.0.0.1:8080";

    /** Optional API token, sent as the X-API-Key header. */
    private String token;

    /** TCP connect timeout. Keep it short: lookups must never stall callers. */
    private Duration connectTimeout = Duration.ofMillis(100);

    /** Per-request read timeout. On timeout the client degrades to "unknown". */
    private Duration readTimeout = Duration.ofMillis(300);

    private Cache cache = new Cache();

    public static class Cache {
        /** Maximum number of cached single-lookup results. */
        private long maximumSize = 10_000;

        /** How long a cached result stays valid. */
        private Duration ttl = Duration.ofHours(24);

        public long getMaximumSize() {
            return maximumSize;
        }

        public void setMaximumSize(long maximumSize) {
            this.maximumSize = maximumSize;
        }

        public Duration getTtl() {
            return ttl;
        }

        public void setTtl(Duration ttl) {
            this.ttl = ttl;
        }
    }

    public boolean isEnabled() {
        return enabled;
    }

    public void setEnabled(boolean enabled) {
        this.enabled = enabled;
    }

    public String getBaseUrl() {
        return baseUrl;
    }

    public void setBaseUrl(String baseUrl) {
        this.baseUrl = baseUrl;
    }

    public String getToken() {
        return token;
    }

    public void setToken(String token) {
        this.token = token;
    }

    public Duration getConnectTimeout() {
        return connectTimeout;
    }

    public void setConnectTimeout(Duration connectTimeout) {
        this.connectTimeout = connectTimeout;
    }

    public Duration getReadTimeout() {
        return readTimeout;
    }

    public void setReadTimeout(Duration readTimeout) {
        this.readTimeout = readTimeout;
    }

    public Cache getCache() {
        return cache;
    }

    public void setCache(Cache cache) {
        this.cache = cache;
    }
}
