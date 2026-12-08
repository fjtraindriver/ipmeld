package com.github.fjtraindriver.ipmeld.client;

import org.junit.jupiter.api.Test;
import org.springframework.boot.autoconfigure.AutoConfigurations;
import org.springframework.boot.test.context.runner.ApplicationContextRunner;

import static org.assertj.core.api.Assertions.assertThat;

class IpMeldAutoConfigurationTest {

    private final ApplicationContextRunner runner = new ApplicationContextRunner()
            .withConfiguration(AutoConfigurations.of(IpMeldAutoConfiguration.class));

    @Test
    void registersClientByDefault() {
        runner.run(context -> {
            assertThat(context).hasSingleBean(IpMeldClient.class);
            assertThat(context).hasSingleBean(IpMeldProperties.class);
        });
    }

    @Test
    void disabledRegistersNoOpClient() {
        runner.withPropertyValues("ipmeld.enabled=false")
                .run(context -> {
                    assertThat(context).hasSingleBean(IpMeldClient.class);
                    IpMeldClient client = context.getBean(IpMeldClient.class);
                    assertThat(client).isInstanceOf(NoOpIpMeldClient.class);
                    assertThat(client.lookup("8.8.8.8").found()).isFalse();
                    assertThat(client.lookupBatch(java.util.List.of("8.8.8.8"))).hasSize(1);
                });
    }

    @Test
    void bindsProperties() {
        runner.withPropertyValues("ipmeld.base-url=http://10.0.0.9:8080", "ipmeld.token=abc")
                .run(context -> {
                    IpMeldProperties properties = context.getBean(IpMeldProperties.class);
                    assertThat(properties.getBaseUrl()).isEqualTo("http://10.0.0.9:8080");
                    assertThat(properties.getToken()).isEqualTo("abc");
                });
    }
}
