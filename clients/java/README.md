# ipmeld Java 客户端（Spring Boot Starter）

给 Spring Boot 项目用的 ipmeld 客户端。引入依赖、写两行配置就能用，业务代码只调一个方法。

它的核心不是省 HTTP 代码，而是把**降级契约**焊死在一处，所有项目自动遵守：

- **永不抛异常**：服务不可达、超时、返回错误，一律降级为 `found=false` 的"未知"结果，不拖累登录等主流程
- **短超时**：连接 100 ms、读取 300 ms（可配）
- **本地缓存**：Caffeine 缓存单查结果（默认 1 万条 / 24 小时）；失败结果不缓存，服务恢复后立即跟上
- **直连**：不走 JVM 代理设置（`http.proxyHost` 等），内网服务直连

## 引入（JitPack）

本仓库是多模块结构，JitPack 按 tag 构建：

```xml
<repositories>
    <repository>
        <id>jitpack.io</id>
        <url>https://jitpack.io</url>
    </repository>
</repositories>

<dependency>
    <groupId>com.github.fjtraindriver.ipmeld</groupId>
    <artifactId>ipmeld-client</artifactId>
    <version>v0.2.0</version> <!-- 换成你要用的仓库 tag -->
</dependency>
```

要求：Spring Boot 3.x、Java 17+。

## 配置

```yaml
ipmeld:
  base-url: http://127.0.0.1:8080   # ipmeld 服务地址
  token: your-token                  # 服务端设了 IPMELD_TOKEN / IPMELD_REQUIRE_TOKEN 时才需要
  # enabled: false                   # 改用空实现：查询一律返回"未知"、不发请求，Bean 仍在，业务代码不用改（适合本地开发）
  # connect-timeout: 100ms
  # read-timeout: 300ms
  # cache:
  #   maximum-size: 10000
  #   ttl: 24h
```

## 使用

```java
@Service
public class LoginLogService {

    private final IpMeldClient ipMeld;

    public LoginLogService(IpMeldClient ipMeld) {
        this.ipMeld = ipMeld;
    }

    public void record(String ip) {
        IpLocation loc = ipMeld.lookup(ip);          // 永不抛异常
        String where = loc.locationText();           // 如 "中国 浙江省 杭州市"，未知时为 ""
        // ...落库
    }
}
```

批量查询（不走缓存，适合统计、补数据等离线场景，单次上限 1000 条、自动分片）：

```java
List<IpLocation> results = ipMeld.lookupBatch(List.of("8.8.8.8", "223.5.5.5"));
```

`IpLocation` 字段与服务端 API 一一对应：`country / countryCode / region / city / isp / asn / organization / latitude / longitude / source / conflict` 等，另有 `isPrivate()`（内网 IP）和上面的 `locationText()` 便捷方法。

## 本地构建

```bash
mvn verify
```

测试使用进程内假 HttpClient，不依赖网络与端口，任何环境结果一致。
