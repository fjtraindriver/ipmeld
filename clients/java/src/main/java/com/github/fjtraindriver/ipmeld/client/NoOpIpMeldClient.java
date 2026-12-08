package com.github.fjtraindriver.ipmeld.client;

import java.util.ArrayList;
import java.util.List;

/**
 * No-op client registered when {@code ipmeld.enabled=false}: every lookup
 * returns "unknown" and no HTTP request is ever made, so business code can
 * inject {@link IpMeldClient} unconditionally in every environment.
 */
public class NoOpIpMeldClient implements IpMeldClient {

    @Override
    public IpLocation lookup(String ip) {
        return IpLocation.unknown(ip);
    }

    @Override
    public List<IpLocation> lookupBatch(List<String> ips) {
        if (ips == null || ips.isEmpty()) {
            return List.of();
        }
        List<IpLocation> out = new ArrayList<>(ips.size());
        for (String ip : ips) {
            out.add(IpLocation.unknown(ip));
        }
        return out;
    }
}
