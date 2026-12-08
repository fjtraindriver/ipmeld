package com.github.fjtraindriver.ipmeld.client;

import com.fasterxml.jackson.databind.ObjectMapper;
import org.springframework.beans.factory.ObjectProvider;
import org.springframework.boot.autoconfigure.AutoConfiguration;
import org.springframework.boot.autoconfigure.condition.ConditionalOnMissingBean;
import org.springframework.boot.context.properties.EnableConfigurationProperties;
import org.springframework.context.annotation.Bean;

/**
 * Registers an {@link IpMeldClient} bean.
 *
 * <p>With {@code ipmeld.enabled=false} a {@link NoOpIpMeldClient} is
 * registered instead of the HTTP client, so injection points keep working
 * in environments without the service (local development, tests).
 * Override by declaring your own {@code IpMeldClient} bean.
 */
@AutoConfiguration
@EnableConfigurationProperties(IpMeldProperties.class)
public class IpMeldAutoConfiguration {

    @Bean
    @ConditionalOnMissingBean(IpMeldClient.class)
    public IpMeldClient ipMeldClient(IpMeldProperties properties, ObjectProvider<ObjectMapper> objectMapper) {
        if (!properties.isEnabled()) {
            return new NoOpIpMeldClient();
        }
        return new DefaultIpMeldClient(properties, objectMapper.getIfAvailable(ObjectMapper::new));
    }
}
