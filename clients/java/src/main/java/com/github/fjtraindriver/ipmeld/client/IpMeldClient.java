package com.github.fjtraindriver.ipmeld.client;

import java.util.List;

/**
 * Client for the ipmeld IP geolocation service.
 *
 * <p>Contract: methods never throw. Any failure (service down, timeout,
 * bad response) degrades to {@link IpLocation#unknown(String)} results, so
 * callers can use this directly in login flows, logging and statistics
 * without wrapping it in try/catch.
 */
public interface IpMeldClient {

    /** Look up one IP (IPv4 or IPv6). Results are cached locally. */
    IpLocation lookup(String ip);

    /** Look up many IPs at once (no caching; intended for offline jobs). */
    List<IpLocation> lookupBatch(List<String> ips);
}
