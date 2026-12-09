# ipmeld

**ipmeld** is a small, fast, self-hosted IP geolocation service that *melds* two free offline databases into one answer:

- **[ip2region](https://github.com/lionsoul2014/ip2region)** — most accurate for Chinese IPs (province / city / ISP)
- **[DB-IP Lite](https://db-ip.com/db/lite.php)** — most accurate for the rest of the world (country / region / city / coordinates / ASN)

One HTTP API for all your projects, one place that keeps the data up to date. No API keys, no per-query fees, no IP ever leaves your own infrastructure.

[中文说明](#中文说明) · [API](#api) · [Java 客户端](#java-客户端spring-boot-starter) · [Deployment](#deployment)

---

## 中文说明

### 为什么要再包一层服务

每个项目单独嵌 IP 库有三个麻烦：数据文件要逐个更新、国内外两个库的融合规则要逐个实现、各语言还要各找一份绑定。ipmeld 把这三件事收口到一个独立服务里：

- **双库融合仲裁**：国内 IP 以 ip2region 为准（省/市/运营商最细），国外 IP 以 DB-IP 为准（国家/州/市/经纬度），ASN/组织来自 DB-IP ASN Lite；两库国家结论不一致时在结果里以 `conflict` 标记，不静默吞掉
- **自动更新**：服务每天检查一次新版数据，下载后先做样本校验（已知 IP 必须查出预期国家），通过才原子换入并热加载，旧版自动备份可回滚；更新失败继续用旧数据服务，不中断
- **轻量快速**：Go 单二进制，查询全在本地内存/内存映射完成，单次查询微秒级，服务空载内存约百 MB 量级
- **现成 Java 客户端**：仓库内置 Spring Boot Starter（见下方 [Java 客户端](#java-客户端spring-boot-starter)），永不抛异常、短超时、本地缓存的降级契约开箱即用，经 JitPack 引入，不必每个项目自己裸调 HTTP

适用场景：登录日志地点、访问统计、异地登录提醒、粗粒度地区判断。
**不适用**：拿城市/运营商结论做风控拦截等硬决策——所有免费库对机房/云厂商 IP 段的定位都可能漂移，这是数据本身的限制。

### 部署（推荐：Docker Compose，不用 clone 代码）

镜像发布在 GHCR 上，部署只需要仓库里那一个 [docker-compose.yml](docker-compose.yml) 文件（复制到服务器任意目录即可），改掉里面的 `IPMELD_TOKEN` 后：

```bash
docker compose up -d   # 拉取 ghcr.io/fjtraindriver/ipmeld:latest 并启动
```

就这些。首次启动时服务会自动下载四个数据库文件（约 190 MB）到数据卷里，然后开始对外服务；后续每天自动检查更新；升级服务本身就是 `docker compose pull && docker compose up -d`。服务只绑在 `127.0.0.1:8080`，对外暴露请走 nginx，仓库里有推荐配置：[deploy/nginx.conf](deploy/nginx.conf)（含 HTTPS、限流、查询缓存、管理端内网限制）。

连 compose 都不想用时，一行 `docker run` 也可以：

```bash
docker run -d --name ipmeld --restart unless-stopped \
  -p 127.0.0.1:8080:8080 -e IPMELD_TOKEN=your-token \
  -v ipmeld-data:/data ghcr.io/fjtraindriver/ipmeld:latest
```

验证：

```bash
curl 'http://127.0.0.1:8080/v1/lookup?ip=223.5.5.5'
curl 'http://127.0.0.1:8080/v1/version'
```

### 其他部署方式

**二进制**：`make build` 得到单个 `ipmeld` 文件，运行时需要一个数据目录：

```bash
bash scripts/download-data.sh ./data        # 手动下载数据（或开启自动更新让服务自己下）
IPMELD_DATA_DIR=./data IPMELD_TOKEN=your-token ./ipmeld
```

**从源码**：`go run ./cmd/ipmeld`，要求 Go 1.26+。

### 配置（环境变量）

| 变量 | 默认值 | 说明 |
|---|---|---|
| `IPMELD_ADDR` | `:8080` | 监听地址 |
| `IPMELD_DATA_DIR` | `./data` | 数据库文件目录 |
| `IPMELD_TOKEN` | 空 | 管理接口令牌；为空时管理接口禁用 |
| `IPMELD_REQUIRE_TOKEN` | `false` | 为 `true` 时查询接口也要求令牌 |
| `IPMELD_AUTO_UPDATE` | `true` | 是否自动检查/下载新版数据 |
| `IPMELD_UPDATE_ON_START` | `true` | 启动后是否立即检查一次更新 |
| `IPMELD_UPDATE_INTERVAL` | `24h` | 更新检查间隔（最小 1h） |

令牌通过请求头传递：`X-API-Key: <token>` 或 `Authorization: Bearer <token>`。

### 数据文件与更新机制

数据目录布局：

```
data/
├── ip2region_v4.xdb      # ip2region IPv4（必需）
├── ip2region_v6.xdb      # ip2region IPv6（可选）
├── dbip-city-lite.mmdb   # DB-IP City Lite（必需）
├── dbip-asn-lite.mmdb    # DB-IP ASN Lite（可选）
├── update-history.jsonl  # 更新检查历史（每次一行 JSON，保留最近 100 条）
└── backup/               # 每次更新前的旧版备份（保留最近 2 份）
```

更新流程：定时（或手动触发）→ 下载到临时文件 → 打开校验 + 样本 IP 断言 → 与现文件比 SHA-256，无变化跳过 → 旧文件移入 `backup/` → 新文件原子改名就位 → 构建新引擎并热切换。任何一步失败都不会影响正在服务的旧数据。

手动触发：`POST /v1/admin/update`（异步，`?wait=true` 同步等待），或 `POST /v1/admin/reload`（仅重新加载数据目录中的文件）。

更新失败排查：每次检查（成功、部分失败、无变化都算）都会追加一行到数据目录的 `update-history.jsonl`，字段含 `checked_at`、`duration_ms`、`success`、`updated`、`errors` 与逐库的 `steps[{name,updated,error}]`，保留最近 100 条，服务重启不丢；进程日志（`docker logs`）同步打印逐库失败与 reload 失败。`GET /v1/version` 的 `update_history` 也会带回最近 20 条，不登服务器也能看。注意内存里的 `update.last_error` 只保留最近一次，会被下一次检查覆盖，追溯旧失败以 history 文件为准。

## API

### `GET /v1/lookup?ip=<ip>`

```json
{
  "ip": "223.5.5.5",
  "found": true,
  "private": false,
  "country_code": "CN",
  "country": "中国",
  "country_en": "China",
  "region": "浙江省",
  "region_en": "Zhejiang",
  "city": "杭州市",
  "city_en": "Hangzhou",
  "isp": "阿里巴巴",
  "asn": 37963,
  "organization": "Hangzhou Alibaba Advertising Co.,Ltd.",
  "latitude": 30.2742,
  "longitude": 120.155,
  "source": "ip2region+dbip",
  "conflict": false
}
```

字段说明：`source` 为 `ip2region` / `dbip` / `ip2region+dbip` / `none`；`conflict: true` 表示两库国家结论不一致（此时按仲裁规则取值，仅作标记供调用方参考）；内网/环回地址返回 `private: true, found: false`；查不到返回 `found: false`。调用方务必做降级：超时（建议 100–200 ms）或服务不可用时按 `found: false` 处理，不要阻塞主流程。

### `POST /v1/batch`

请求体 `{"ips": ["8.8.8.8", "223.5.5.5"]}`（单次最多 1000 个），返回 `{"results": [...]}`，顺序与请求一致，非法 IP 在对应条目带 `error` 字段。

### `GET /v1/version`

返回服务版本、各数据库文件的大小/更新时间（MMDB 含构建时间）与自动更新状态（上次检查/成功时间、最近一次更新了哪些库），以及 `update_history`：最近 20 条落盘的更新检查记录（完整历史见数据目录 `update-history.jsonl`，最近 100 条）。

### `GET /healthz`

`200 {"status":"ok"}`，引擎未加载时返回 503。

## Java 客户端（Spring Boot Starter）

Spring Boot 项目不必裸调 HTTP：仓库内置客户端 [`clients/java`](clients/java/README.md)，经 JitPack 引入——注意 JitPack 不是 Maven Central，**仓库声明和依赖两段都要加**：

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
    <version>v0.2.1</version>
</dependency>
```

（用了阿里云等镜像的还要在 settings.xml 里把 jitpack.io 从 `mirrorOf` 中排除，详见客户端 README 的引入说明与常见问题。）

注入 `IpMeldClient` 后调 `lookup(ip)` 即可：**永不抛异常**（服务不可达一律降级为"未知"）、连接 100 ms / 读取 300 ms 短超时、Caffeine 本地缓存，失败不缓存。没有服务的环境（如本地开发）配 `ipmeld.enabled=false` 即切换为空实现，查询一律返回"未知"，Bean 照常存在、业务代码不用改。用量与配置见客户端 README。

## Deployment

The recommended setup is the published GHCR image with Docker Compose (see above) — no source checkout needed: the service binds to localhost, downloads its databases on first boot, updates them daily, and is meant to sit behind the provided [nginx configuration](deploy/nginx.conf). A single static binary is also available via `make build`.

## Publishing images (maintainers)

Images are built by GitHub Actions and pushed to GHCR. The workflow file is kept at [deploy/docker-publish.workflow.yml](deploy/docker-publish.workflow.yml) and must be copied to `.github/workflows/docker-publish.yml` once (via the web UI). After that, pushing a tag such as `v0.1.0` (or running the workflow manually) publishes `ghcr.io/fjtraindriver/ipmeld:<version>` and `:latest` for linux/amd64 and linux/arm64. Set the package visibility to **Public** so deployments can pull anonymously.

## Attribution & License

- IP geolocation data by [DB-IP](https://db-ip.com), licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/): **any page that displays lookup results must include a link back to DB-IP.com** ("IP Geolocation by DB-IP"). Centralizing lookups in this service does not remove that obligation from downstream projects.
- ip2region data and code are under Apache-2.0 / MIT (see the ip2region project).
- ipmeld itself is released under the MIT License (see [LICENSE](LICENSE)).
