package com.github.fjtraindriver.ipmeld.client;

import com.fasterxml.jackson.databind.ObjectMapper;
import org.springframework.beans.factory.ObjectProvider;
import org.springframework.boot.autoconfigure.AutoConfiguration;
import org.springframework.boot.autoconfigure.condition.ConditionalOnMissingBean;
import org.springframework.boot.autoconfigure.condition.ConditionalOnProperty;
import org.springframework.boot.context.properties.EnableConfigurationProperties;
import org.springframework.context.annotation.Bean;

/**
 * Registers an {@link IpMeldClient} bean. Disable with
 * {@code ipmeld.enabled=false}; override by declaring your own
 * {@code IpMeldClient} bean.
 */
@AutoConfiguration
@EnableConfigurationProperties(IpMeldProperties.class)
@ConditionalOnProperty(prefix = "ipmeld", name = "enabled", havingValue = "true", matchIfMissing = true)
public class IpMeldAutoConfiguration {

    @Bean
    @ConditionalOnMissingBean(IpMeldClient.class)
    public IpMeldClient ipMeldClient(IpMeldProperties properties, ObjectProvider<ObjectMapper> objectMapper) {
        return new DefaultIpMeldClient(properties, objectMapper.getIfAvailable(ObjectMapper::new));
    }
}
