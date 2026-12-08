package com.github.fjtraindriver.ipmeld.client;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonProperty;

import java.util.StringJoiner;

/**
 * One merged lookup result from the ipmeld service.
 *
 * <p>When the service cannot answer (or cannot be reached), {@link #unknown(String)}
 * is returned instead of throwing: {@code found == false} and {@code source == "none"}.
 */
@JsonIgnoreProperties(ignoreUnknown = true)
public record IpLocation(
        String ip,
        boolean found,
        @JsonProperty("private") boolean isPrivate,
        @JsonProperty("country_code") String countryCode,
        String country,
        @JsonProperty("country_en") String countryEn,
        String region,
        @JsonProperty("region_en") String regionEn,
        String city,
        @JsonProperty("city_en") String cityEn,
        String isp,
        Integer asn,
        String organization,
        Double latitude,
        Double longitude,
        String source,
        boolean conflict) {

    /** The fail-safe result used whenever no answer is available. */
    public static IpLocation unknown(String ip) {
        return new IpLocation(ip, false, false, null, null, null, null, null,
                null, null, null, null, null, null, null, "none", false);
    }

    /** "中国 浙江省 杭州市"-style text for logs and list pages; empty when unknown. */
    public String locationText() {
        StringJoiner joiner = new StringJoiner(" ");
        if (country != null && !country.isBlank()) {
            joiner.add(country);
        }
        if (region != null && !region.isBlank()) {
            joiner.add(region);
        }
        if (city != null && !city.isBlank() && !city.equals(region)) {
            joiner.add(city);
        }
        return joiner.toString();
    }
}
