# 本 Fork 特色功能说明

## 功能概览

1. **新增 YAML 格式配置与配置过滤器（Filter）**
2. **支持 nowhere protocol**
3. **支持 xhttp 与 vless enc 以及完全上下行分离**
4. **新增 nested（嵌套代理）组**
5. **修复文件监控失效问题**
6. **新增可解除原版文件校验、强制拉取限制以及支持 provider-dns 覆写**
7. **新增 Socket 监听与拨号支持（UDS）**
8. **改进的自动组**
9. **reality 现在支持 mldsa65 签名和版本伪装**
10. **reality 现在支持 fallback**
11. **支持 quicx protocol**
12. **新增 smart 组**
13. **支持 AnyX 代理协议和幻影 TLS（PTLS）**

    **附录一 vless 完整配置及参数介绍**

---

## 1. 配置过滤器

在配置的解析阶段（parsing）根据指定规则执行模板复用、条件覆盖与条目过滤，直接丢弃未匹配的配置条目，且所有 `filter_*` 辅助字段在预处理完成后均自动清除，因此不会对核心运行造成性能负担或类型解析错误。

### 配置参数

- **`filter_regex`** (`string`)：用于过滤条目的正则表达式。置于配置文件顶层。
- **`filter_reverse`** (`bool`)：默认值为 `false`。置于配置文件顶层。
  - `false`：保留匹配成功的条目，丢弃未匹配的条目。
  - `true`：保留未匹配的条目，丢弃匹配成功的条目。
- **`filter_template`** (`map[string]map[string]any`)：默认为空，用于定义公共配置模板字典。置于配置文件顶层。
  - 仅用于被 `filter_option` 引用，解析后立即从顶层移除，不流入运行时。
  - 模板内部若包含 `filter_*` 字段，引用时会自动剥离。
- **`filter_mark`** (`string` | `string[]`)：默认为空，用于标记需要匹配的条目或补丁字典。
  - **留空时**：该条目不参与过滤，任何情况下均默认保留。
  - **为数组时**：需数组内的所有元素均满足匹配条件才视作匹配成功（AND 逻辑），否则按匹配失败处理。
- **`filter_option`** (`string` | `map[string]any` | `[]any`)：默认为空，用于继承模板或执行参数覆盖。
  - **为字符串时**：引用 `filter_template` 中的同名模板作为缺省值补充，仅填补当前对象缺失的字段，不覆盖已有字段。
  - **为字典时**：作为高优先级补丁直接覆写当前对象层级的同名配置项；当子键键值为 `null` 时，从当前对象层级中移除原有同名配置项。字典内部支持声明自身的 `filter_mark` 进行条件过滤，未命中时整块丢弃。
  - **为数组时**：按数组先后顺序依次执行上述模板引用或补丁覆写。
- **`$rand(...)` 随机宏**：仅在 `filter_option` 的补丁字典中生效，支持原位生成随机值并还原原生类型或内联拼接。
  - `$rand([min, max])`：生成闭区间随机整数（自动转为数值类型）。
  - `$rand({item1, item2, ...})`：从集合中随机抽选一项。
  - `$rand(uuid)`：生成标准 UUID v4 字符串。
  - `$rand(hex, N)`：生成 $N$ 字节随机十六进制字符串（长度为 $2N$）。
  - `$rand(base64, N)`：生成 $N$ 字节随机 Base64 字符串。
  - `$rand(string, N)`：生成 $N$ 位随机字母与数字组合（`[0-9a-zA-Z]`）。

### 配置示例

以下配置示例展示了如何同时启用 `mixed`、`ebpf` 和 `tproxy`，并排除 `tun`：

```json
{
  "filter_regex": "ebpf|tproxy",
  "filter_reverse": false,
  "inbounds": [
    {
      "type": "mixed",
      "tag": "mixed-in"
    },
    {
      "type": "ebpf",
      "tag": "ebpf-in",
      "filter_mark": "ebpf"
    },
    {
      "type": "tproxy",
      "tag": "tproxy-in",
      "filter_mark": "tproxy"
    },
    {
      "type": "tun",
      "tag": "tun-in",
      "filter_mark": "tun"
    }
  ]
}
```

以下配置展示了 `filter_template`、`filter_option`、字段覆盖与删除、以及 `$rand(...)` 宏的用法：

```json
{
  "filter_regex": "prod",
  "filter_reverse": false,
  "filter_template": {
    "base_inbound": {
      "listen": "0.0.0.0",
      "sniffing": true,
      "udp_timeout": 300
    }
  },
  "inbounds": [
    {
      "type": "mixed",
      "tag": "mixed-in",
      "port": 1080,
      "filter_option": "base_inbound"
    },
    {
      "type": "tun",
      "tag": "tun-in",
      "filter_option": [
        "base_inbound",
        {
          "filter_mark": "prod",
          "interface_name": "sing-box_$rand(string, 8)",
          "port": "$rand([20000, 30000])",
          "udp_timeout": 600
        },
        {
          "filter_mark": "dev",
          "sniffing": null
        }
      ]
    }
  ]
}
```

> **注意**：
>
> 当 `filter_regex` 为空或未设置时，所有的 `filter_mark` 匹配都会失败，即所有带有 `filter_mark` 的条目都会被丢弃。如果开启了 `filter_reverse` ，则情况刚好相反，所有带有 `filter_mark` 的条目都会被保留。
>
> 配置过滤器是预处理机制，不是正式的参数，它是基于文件的。也就是说每一个文件都可以有自己的 `filter_*` 字段，且不同文件之间互不共享。
>
> 为保证配置的确定性与安全性，`$rand(...)` 宏仅在 `filter_option` 的补丁字典（Object）中解析求值。直接写在常规属性或模板中的 `$rand(...)` 将保持为普通字面量字符串，不会被求值。

---

## 2. nowhere protocol 支持

本功能实现直接取自：[ohmycggk/sing-box](https://github.com/ohmycggk/sing-box)

详细配置规范请参阅上游项目文档：
- [Nowhere 入站配置文档](https://github.com/ohmycggk/sing-box/blob/feat/nowhere2/docs/configuration/inbound/nowhere.zh.md)
- [Nowhere 出站配置文档](https://github.com/ohmycggk/sing-box/blob/feat/nowhere2/docs/configuration/outbound/nowhere.zh.md)

### 特性说明
- **支持死信道填充**：可选在死信道上发送填充包来提高隐蔽性。

#### 入站参数（`"type": "anyx"`）

- **`padding_scheme`** (`string[]`)：服务端下发并执行的流量填充策略。
  - `["off"]`：关闭填充。
  - `["auto"]`：每次启动时随机生成填充脚本。
  - 自定义规则数组：如 `["stop=8", "0=30-30", "1=100-200", "2=300-400,c,500-600"]`。
- **`padding_scheme_interval`** (`Duration`)：可以设置更新自动生成填充策略的间隔，会在这个间隔的70%-130%中随机选一个时间节点来生成。

> **注意**：
>
> 当 `padding_scheme` 被显式设置且不为 `off` 时，丧失与原版协议实现的兼容性。

---

## 3. vless enc 与 xhttp 以及 mldsa65 支持

本功能实现直接取自：[MiChongs/sing-box](https://github.com/MiChongs/sing-box)

完整对齐 `Xray-core v26.9.30` 的 `XHTTP (splithttp)` 传输层实现，同时支持入站（Inbound）与出站（Outbound），涵盖 H1 / H2 / H3 全协议栈、XMUX 多路复用、QUIC 拥塞控制扩展、完整上下行分离（`download_settings`）及订阅转换与 Provider 覆写。

### 特性说明

- **双端完整支持**：入站与出站均原生支持 `stream-one`、`stream-up`、`packet-up` 及 `auto` 传输模式。
- **完全上下行分离**：通过 `download_settings` 支持独立配置下行链路的服务器地址、TLS / REALITY 握手参数、底层拨号器（Dialer）及 XHTTP 协议参数。
- **浏览器 Header 伪装与 QUIC 扩展**：支持通过 `user_agent` 自动套用主流浏览器默认 Header 集合；在 HTTP/3（`alpn` 含 `"h3"`）下支持切换 `bbr`、`reno` 或 `force-brutal` 拥塞控制。
- **Range 动态区间**：所有区间类参数（`XHTTPRange`）均同时支持填入固定整数（如 `1000`）或范围字符串（如 `"100-1000"`）。

> **注意**：
> - 以下示例仅展示**简化版本**。
> - 如果想了解完整参数内容，请查阅附录。

#### 入站配置示例

以下示例tls入站：

```json
{
  "inbounds": [
    {
      "type": "vless",
      "tag": "vless-xhttp-in",
      "listen": "::",
      "listen_port": 443,
      "decryption": "YOUR_DEC",
      "users": [
        {
          "name": "user1",
          "uuid": "YOUR_UUID",
          "flow": "xtls-rprx-vision"
        }
      ],
      "tls": {
        "enabled": true,
        "server_name": "www.example.com",
        "alpn": [
          "h2",
        ],
        "certificate_path": "/path/to/cert.crt",
        "key_path": "/path/to/private.key"
      },
      "transport": {
        "type": "xhttp",
        "host": [
          "www.example.com",
          "cdn.example.com"
        ],
        "path": "/xhttp",
        "mode": "auto",
        "headers": {
          "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64)"
        }
      }
    }
  ]
}
```

#### 出站配置示例

以下示例reality出站：

```json
{
  "outbounds": [
    {
      "type": "vless",
      "tag": "vless-xhttp-out",
      "server": "up.example.com",
      "server_port": 443,
      "uuid": "YOUR_UUID",
      "packet_encoding": "xudp",
      "flow": "xtls-rprx-vision",
      "encryption": "YOUR_ENC",
      "tls": {
        "enabled": true,
        "server_name": "up.example.com",
        "alpn": [
          "h2"
        ],
        "utls": {
          "enabled": true,
          "fingerprint": "chrome"
        }
      },
      "transport": {
        "type": "xhttp",
        "host": [
          "www.disney.com"
        ],
        "path": "/xhttp",
        "mode": "packet-up",
        "headers": {
          "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64)"
        }
      }
    }
  ]
}
```

---

## 4. nested（嵌套代理）组支持

`nested` 组用于实现链路嵌套代理：
- **逻辑模型**：可视为支持 `detour`（入口节点）的 `selector` 选择器。
- **内部实现**：在内存中动态生成影子节点并注册到 `outboundmanager` 中统一维护其生命周期。
- **防泄漏机制**：当 `nested` 自身或指定的 `detour` 节点中任意一方发生降级并回退至 `compatible` 状态时，`nested` 将直接阻断所有流量以防止内层 IP 泄露或外层 IP 被对端探测。

### 参数说明

- **`interval`** (`Duration`)：后台健康探测轮询周期。默认 `3m`。
- **`idle_timeout`** (`Duration`)：无连接时停止健康轮询的超时时间。默认 `30m`。
- **`detour`**：入口节点（嵌套代理的外层链路）。
- **`outbounds` / `providers`**：出口节点候选列表（嵌套代理的内层链路），继承了 `selector` 的手动选择功能。

### 配置示例

```json
{
  "outbounds": [
    {
      "type": "nested",
      "tag": "节点嵌套",
      "detour": "entry-node",
      "providers": [
        "provider1"
      ],
      "outbounds": [
        "exit-node-01"
      ]
    }
  ]
}
```

---

## 5. 本地文件监控修复

**问题修复**：解决了 `local` 类型的 `rule-set` 与 `provider` 文件监控失效的问题。

- **问题原因**：传统监控逻辑仅绑定文件本身的 `inode`。现代编辑器为了保证写入操作的原子性，在保存文件时通常采用“写入临时新文件后重命名替换”的机制，导致原文件 `inode` 发生变更，核心无法感知内容修改。
- **优化方案**：现改为同时监控目标文件的 `inode` 及其所属的父级目录。当目录发生变动事件时，会自动扫描其下正在引用的文件，若检测到变化则即刻触发重新加载。
- **建议**：由于目录变动会触发扫描，建议将 `local` 类型的 `rule-set` 与 `provider` 放置在专用的独立目录中。

---

## 6. 新增可解除原版文件校验、强制拉取限制以及支持 provider-dns 覆写

### 原版行为

在原版（无 provider 特性）以及 reF1nd 分支中，以下三种情况会触发核心启动时的远程文件强制拉取：
1. 配置文件中的目标 `url` 发生变更；
2. 本地文件哈希值与上次更新记录不一致；
3. 超出设定的更新周期（`update_interval`）。

其中，**情况 1 与 2** 若拉取失败会直接导致核心崩溃（Crash），**情况 3** 失败后则允许正常启动。

### 新增控制参数

现支持通过以下两个参数灵活解除上述限制：

- **`remote_verify`** (`bool`)：默认值为 `true`（保持原版行为）。
  - 设置为 `false` 时：只要本地指定路径已存在对应文件，无论是否满足上述 3 种情形，都不会触发强制拉取，核心直接载入现有文件启动（若本地文件不存在则依旧执行拉取）。
- **`remote_force_fetch`** (`bool`)：默认值为 `true`（保持原版行为）。
  - 设置为 `false` 时：即使拉取失败，核心亦可继续启动。此时拉取失败的 `rule-set` 将失效（对任意匹配请求均返回 `false`）；拉取失败的 `provider` 将被置空。若某代理组引用的 provider 为空且无其他备用节点，该组将自动回退为 `compatible`（直连行为）。

### 配置示例

```json
{
  "remote_verify": false,
  "remote_force_fetch": true
}
```

### 支持 provider-dns 覆写

支持自动提取订阅源（Clash 配置中的 `proxy-server-nameserver` / `nameserver`，或 sing-box 订阅中的 `route.default_domain_resolver` / `dns.servers`）内置的 DNS 服务器并聚合成私有 DNS 组，用于出站节点自身的域名解析。

Clash/Mihomo 优先提取 `proxy-server-nameserver`（缺省回退 `nameserver` ），sing-box 则依序检索默认路由解析器、`final` 及首项服务器并自动解包 `group` 。

#### 配置参数（位于 `providers[].override_dialer.provider_domain_resolver`）

支持直接配置为布尔值或详细对象（双模支持）：
- **简写形式**（`bool`）：
  - 填 `true`：以默认参数直接激活。
- **完整对象形式**：
  - **`enabled`** (`bool`)：是否启用覆写。默认为 `true`。
  - **`resolver`** (`string`)：用于解析订阅内域名型 DNS 服务器（如 `doh.pub`）的上游解析器 Tag。留空时自动回退至全局 `route.default_domain_resolver`。
  - **`resolver_strategy`** (`string`)：解析订阅内域名型 DNS 时所用的策略。可选 `prefer_ipv4`、`prefer_ipv6`、`ipv4_only`、`ipv6_only`，默认 `prefer_ipv6`。
  - **`outbound_strategy`** (`string`)：出站节点在通过提取出的订阅 DNS 解析节点域名时所用的策略。默认 `prefer_ipv6`。

> - 若订阅源中未提供任何可用 DNS 服务器，或提取出的 DNS 初始化失败，核心会自动将节点的域名解析器安全回退为全局默认配置，不会引发进程崩溃。

#### 配置示例

```json
{
  "providers": [
    {
      "tag": "remote-sub",
      "type": "remote",
      "url": "https://example.com/sub",
      "override_dialer": {
        "provider_domain_resolver": {
          "enabled": true,
          "resolver": "dns_direct",
          "resolver_strategy": "prefer_ipv4",
          "outbound_strategy": "prefer_ipv4"
        }
      }
    }
  ]
}
```

---

## 7. Socket 监听与拨号支持（UDS）

现已支持通过 Unix Domain Socket (UDS) 进行进程间通信：
- **适用场景**：入站（Inbound）与出站（Outbound）均可生效。仅适用于基于具体端口监听/拨号的协议（如 `mixed`、`vless` 等；`tun`、`ebpf`、`direct` 等无端口绑定的协议不适用）。
- **协议兼容**：仅支持 TCP 。
- **参数配置**：无需引入额外字段，直接复用原有的 `listen` 和 `server` 字段，填入本地 Socket 文件的绝对路径（如 `/tmp/sing-box.sock`）。
- **端口行为**：当 `listen` 或 `server` 填入 Socket 路径时，原有的 `listen_port` 与 `server_port` 参数将自动失效，但保留配置不会引发解析报错。
- **权限要求**：运行 sing-box 的系统用户必须对该 Socket 文件及其所在路径具备读写执行权限。

### 配置示例

```json
{
  "inbounds": [
    {
      "type": "vless",
      "tag": "vless_raw-in",
      "listen": "/dev/shm/sing-box.sock",
      "users": [ {
          "uuid": "00000000-0000-0000-0000-000000000000"
        } ]
    }
  ],
  "outbounds": [
    {
      "type": "vless",
      "tag": "vless-out",
      "server": "/dev/shm/xray.sock",
      "uuid": "00000000-0000-0000-0000-000000000000"
    }
  ]
}
```

基于UDS出入站可以高效地与其他核心进行交流，比如 `xray-core` 。
以下是 `xray-core` 的配置示例。

```json
{
  "inbounds": [
    {
      "protocol": "vless",
      "tag": "vless-in",
      "listen": "/dev/shm/xray.sock,0666",
      "settings": {
        "users": [ {
            "id": "00000000-0000-0000-0000-000000000000",
            "level": 0
          } ],
        "decryption": "none"
      }
    }
  ],
  "outbounds": [
    {
      "protocol": "vless",
      "tag": "vless-out",
      "settings": {
        "vnext": [ {
            "address": "/dev/shm/sing-box.sock",
            "users": [ {
                "id": "00000000-0000-0000-0000-000000000000",
                "encryption": "none"
              } ] } ]
      }
    }
  ]
}
```

> **注意**：
>
> 官方版本仅支持UDS监听，**不支持Vless-raw的UDS拨号**，如果你需要用到这个功能，请用我的修改版。

---

## 8. 改进的自动组

参考了 [mihomo](https://github.com/MetaCubeX/mihomo) 的部分实现对自动组进行了改进，覆盖范围包括 `urltest` 和 `loadbalance` 。

### 新机制引入和改进
* **两阶段裁决**：引入Mihomo的两阶段裁决模型，采用**全局极值搜索**与**在用节点容差防抖**机制来决定最终节点选择。
* **冷启动随机盲选**：未获取有效延迟的初始阶段采用协议匹配下的随机盲选，消除首节点流量踩踏。
* **状态机改进**：修复了闲置休眠（`idle_timeout`）逃逸问题，后台探测与退避机制严格受活跃状态约束。

### 冷启动测速退避重试
核心启动后不立即发起探测，而是预留网络就绪缓冲期，按如下时间窗口进行退避重试：
* **重试窗口**：启动后 `15s` $\rightarrow$ `35s` $\rightarrow$ `60s`。当探测成功或检测到可用节点时退出重试。
* **边界限制**：重试间隔不会超出设定的 `interval`。
* **有限测试**：若盲选到的失效节点发生连接失败时，该组会优先进行测试。也就是“先测有用的”，避免流量踩踏导致的检测失准。

### 稀疏可用性检测
* **防抖**：在当前节点建连失败后，系统会暂时保持当前状态 `3s` ，3 秒后再触发针对该节点的轻量可用性检测。
* **可用性**：该检测仅验证节点连通性，不关心具体延迟。失败后若无可用节点，则盲选。由此发起的全量探测最小间隔为 `90s` 。
* **节点信任**：若检测通过，则在接下来的 `1min` 内均视该节点为可用状态，期间即使出现个别连接失败也不会再次重测。

### URLTest 支持手动选择节点
现在 `urltest` 组已支持像 `selector` 一样手动指定当前使用的节点：
* **切换与校验逻辑**：在手动指定目标节点时，核心将自动对该节点进行即时延迟测定：
* **节点可用**：成功切换至所选节点，并重置当前组下一次自动检测的倒计时为 `interval`。
* **节点不可用**：直接拒绝切换，维持原状态不变。

> **使用注意**：
>
> 手动选择的节点**不具备永久优先级（特权）**，该操作本质上仅是重置了所在组的检测计时周期。当下一个自动检测周期到达时，核心仍会照常进行全组测速与自动选择；若手动指定的节点当前并非最优且延迟差值超出了设定的 `tolerance`（容差），该节点仍会被自动切换替换。

---

## 9. reality现在支持mldsa65签名和版本伪装

修改了 MetaCubeX/utls 的 REALITY 协议扩展实现，新增mldsa65数字签名和版本伪装功能。。

### 特性说明

- **ML-DSA-65数字签名**： REALITY 现在支持 mldsa65 数字签名，字段格式和 xray-core 相同。
- **MLKEM768密钥交换与自适应降级**：现在服务端可通过 `key_share` 主动设定协商策略，而不是被动使用X25519（即使实现支持）。
- **版本伪装**：支持客户端在 ClientHello 中封装自定义协议版本信息，用以和 xray-core 顺利通信。
- **配置覆写**：支持客户端在 Provider 中将出站覆写成自定义参数。

### 配置参数

#### 入站参数
- **`mldsa65_seed`** (`string`)：填入mldsa65的seed，可使用 `xray mldsa65` 命令生成，为空时禁用。
- **`key_share`** (`string`)：密钥交换策略。默认值为 `hybrid`。可选值有 `classical` 和 `hybrid`。
  - `classical`：仅使用经典 `X25519` 密码套件。
  - `hybrid`：同时支持 `X25519` 和 `X25519MLKEM768` ，若客户端或目标网站不支持 `X25519MLKEM768` ，则回退到 `X25519` 。

#### 出站参数
- **`mldsa65_verify`** (`string`)：填入mldsa65的verify，可使用 `xray mldsa65` 命令生成，为空时禁用。
- **`key_share`** (`string`)：密钥交换策略。默认值为 `hybrid`。可选值有 `classical` 和 `hybrid`。
  - `classical`：仅使用经典 `X25519` 密码套件。
  - `hybrid`：优先尝试 `X25519MLKEM768` ，若失败，则回退到 `X25519` 。
- **`version`** (`string`)：版本伪装。默认值为 `26.3.27`。手动填写可覆盖默认值，格式为三段数字。

#### Provider参数 （也会覆写 `transport.download.tls.reality` 中的相应参数）
- **`override_tls.reality.key_share`** (`string`)：覆写客户端的密钥交换策略。
- **`override_tls.reality.version`** (`string`)：覆写伪装版本号。

### 配置示例

#### 服务端配置（Inbound）
```json
{
  "inbounds": [
    {
      "type": "vless",
      "tag": "vless-reality-in",
      "listen": "::",
      "listen_port": 443,
      "users": [ {
          "uuid": "00000000-0000-0000-0000-000000000000"
        } ],
      "tls": {
        "enabled": true,
        "server_name": "www.example.com",
        "reality": {
          "enabled": true,
          "handshake": {
            "server": "www.example.com",
            "server_port": 443
          },
          "private_key": "YOUR_PRIVATE_KEY",
          "short_id": [
            "0123456789abcdef"
          ],
          "key_share": "hybrid",
          "mldsa65_seed": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
        }
      }
    }
  ]
}
```

#### 客户端配置（Outbound）
```json
{
  "outbounds": [
    {
      "type": "vless",
      "tag": "vless-reality-out",
      "server": "your.server.ip",
      "server_port": 443,
      "uuid": "00000000-0000-0000-0000-000000000000",
      "tls": {
        "enabled": true,
        "server_name": "www.example.com",
        "utls": {
          "enabled": true,
          "fingerprint": "chrome"
        },
        "reality": {
          "enabled": true,
          "public_key": "YOUR_PUBLIC_KEY",
          "short_id": "0123456789abcdef",
          "key_share": "hybrid",
          "mldsa65_verify": "YOUR_MLDSA65_PUBLIC_KEY",
          "version": "26.9.99"
        }
      }
    }
  ]
}
```
#### Provider配置
```json
{
  "providers": [
    {
      "tag": "provider1",
      "type": "remote",
      "url": "your_provier_url",
      "path": "./provider1.json",
      "override_tls": {
        "reality": {
          "key_share": "hybrid",
          "version": "26.9.99"
        }
      }
    }
  ]
}
```

---

## 10. reality 现在支持 fallback

现已支持在入站 REALITY 握手层实现统一流量回落（Fallback）。

### 特性说明

- **REALITY 回落**：当客户端认证失败或判定为探测/非 REALITY 流量时，自动重放物理握手首包并转发至目标服务，支持 QPS 频次限制与 QoS 带宽整形。
- **UDS 支持**：两种回落均支持UDS后端。

### 配置参数

- **`enabled`** (`bool`)：用于控制是否启用回落。不填或为 `true` 时启用。
- **`server`** (`string`)：回落目标地址。支持 IP、域名或 UDS 路径。留空时自动复用 REALITY 伪装目标。
- **`server_port`** (`uint16`)：回落目标端口。当 `server` 为 UDS 路径时失效；留空时继承伪装目标端口。
- **`timeout`** (`string`)：回落连接的空闲超时时间。默认值为 `30s`。
- **`qos`** (`string`)：回落链路的双向带宽速率限制，支持格式如 `"20kb/s"`、`"10MB/s"` 等。默认值为 `"20kb/s"`。
- **`max_conn`** (`string`)：每秒最大允许触发回落的新建连接数（QPS 限制），支持格式如 `"10"`、`"10/s"`、`"600/m"` 等。默认值为 `"10"`。

### 配置示例

```json
{
  "inbounds": [
    {
      "type": "vless",
      "tag": "vless-reality-in",
      "listen": "::",
      "listen_port": 443,
      "users": [ {
          "uuid": "00000000-0000-0000-0000-000000000000"
        } ],
      "tls": {
        "enabled": true,
        "server_name": "www.example.com",
        "reality": {
          "enabled": true,
          "handshake": {
            "server": "127.0.0.1",
            "server_port": 8443
          },
          "private_key": "YOUR_PRIVATE_KEY",
          "short_id": "0123456789abcdef",
          "fallback": {
            "enabled": true,
            "server": "127.0.0.1",
            "server_port": 8443,
            "timeout": "5s",
            "max_conn": "20",
            "qos": "50kb/s"
          }
        }
      }
    }
  ]
}
```

---

## 11. 支持 quicx protocol

本功能实现直接取自：[BanYeHanFeng/sing-box](https://github.com/BanYeHanFeng/sing-box)

详细配置规范请参阅上游项目文档：
- [QUICX 入站配置文档](https://github.com/BanYeHanFeng/sing-box/blob/BanYeHanFeng-dev/docs/configuration/inbound/quicx.zh.md)
- [QUICX 出站配置文档](https://github.com/BanYeHanFeng/sing-box/blob/BanYeHanFeng-dev/docs/configuration/outbound/quicx.zh.md)

> **使用注意**：
> - 原版实现的 `qlog` 机制在修改过的 `sing-quic` 里面。导致并没有被带入到本分支中。
> - 所以 `qlog_directory` 和 `qlog_max_size` 两个参数是失效的，即使设置也没有意义。（但为了和上游保持同步，我们还是保留了这些参数）

---

## 12. smart 组支持

本功能实现直接取自：[MiChongs/sing-box](https://github.com/MiChongs/sing-box)

详细配置规范请参阅上游项目文档：
- [MiChongs/sing-box 配置文档](https://github.com/MiChongs/sing-box)

### 特性说明

- **三种出站类型**：
  - `smart`：单出口自适应智能优选组。
  - `smart-loadbalance`：区域池化与连接级分散分流负载均衡组。
  - `smart-region`：挂载于 `smart-loadbalance` 下的固定区域子出站。
- **Smart 独立存储**：数据从 `cache_file` 中剥离出来独立存储为 `smart.db`，由全局单例服务托管生命周期，支持配置自定义 `path`。
- **GeoX 选项解耦**：`geox` 选项移动至 `experimental.smart`，恢复各数据库独立的 `path` 与 `url` 结构定义。
- **Collector 分卷轮换**：特征训练数据收集器支持分卷轮换（Rolling Chunks）。可配置单文件大小上限与保留文件数量，当主文件写满时自动归档轮替，新数据自动顶掉最旧数据，避免磁盘占满或采集器僵死。
- **Clash API 控制面**：挂载 `/smart` 路由接口，支持通过 Clash API 查询策略组状态、诊断评分与实时切换，通过 `with_smart` 构建标签按需编译与存根隔离。

### 配置参数

#### 1. 全局实验性配置（位于 `experimental.smart`）

- **`path`** (`string`)：持久化数据库 `smart.db` 的文件路径。留空默认为 `"smart.db"`。
- **`lightgbm`** (`SmartLightGBMOptions`)：机器学习预测模型配置。
  - `model_path` (`string`)：本地模型二进制文件保存路径。默认为 `"smart_lgbm_model.bin"`。
  - `auto_update` (`bool`)：是否自动检查更新远程模型。
  - `url` (`string`)：远程模型文件下载 URL。
  - `update_interval` (`Duration`)：模型检查更新间隔。
  - `http_client` (`HTTPClientOptions`)：下载模型时引用的独立 HTTP 客户端配置。
  - `download_detour` (`string`)：下载模型时指定使用的出站标签。
- **`collector`** (`SmartCollectorOptions`)：特征训练数据收集器配置。
  - `path` (`string`)：样本保存的 CSV 文件路径。默认为 `"smart_weight_data.csv"`。
  - `size_limit_mb` (`float64`)：**单分卷** CSV 文件最大体积限制（MB），默认为 `100`。
  - `max_files` (`int`)：分卷轮换保留的文件数量上限。
    - 留空或 `<= 0`（默认）：不轮换，单文件写满即停止收集（保持原版行为）。
    - 设为 `1`：写满即清空当前文件重写（仅保留最新分卷）。
    - 设为 `> 1`：启用分卷轮换，当前文件写满后自动向后滚动重命名（`.1`、`.2` 等），超过该数量的最旧文件将被自动删除淘汰。
- **`geox`** (`GeoXOptions`)：全局地理与资产数据库配置。
  - `enabled` (`bool`)：GeoX 资产管理服务总开关。
  - `geoip` (`GeoXAssetOptions`)：GeoIP 二进制数据库配置，含 `url`（下载地址）与 `path`（本地路径）。
  - `geosite` (`GeoXAssetOptions`)：GeoSite 二进制数据库配置，含 `url`（下载地址）与 `path`（本地路径）。
  - `mmdb` (`GeoXAssetOptions`)：Country MMDB 数据库配置，含 `url`（下载地址）与 `path`（本地路径）。
  - `asn` (`GeoXAssetOptions[]` | `GeoXAssetOptions`)：ASN 数据库配置，支持单对象或对象数组，含 `url`（下载地址）与 `path`（本地路径）。
  - `auto_update` (`bool`)：是否定时自动检查并下载数据库更新。
  - `update_interval` (`Duration`)：数据库自动更新周期。
  - `http_client` (`HTTPClientOptions`)：下载资产时引用的独立 HTTP 客户端配置。
  - `download_detour` (`string`)：下载资产时指定使用的出站标签。

#### 2. `smart` 出站参数（`"type": "smart"`）

- **基础继承项**：`outbounds`（静态节点列表）、`providers`（节点提供者列表）、`include`（匹配保留正则）、`exclude`（匹配排除正则）、`use_all_providers`（是否引入所有已配置的 provider 节点）。
- **`url`** (`string`)：健康检测与延迟测定目标 URL。默认为 `"https://www.gstatic.com/generate_204"`。
- **`interval`** (`Duration`)：后台健康探测轮询周期。默认 `3m`。
- **`expected_status`** (`string`)：健康探测期望的 HTTP 状态码匹配表达式（如 `"204"`、`"200-299"`）。
- **`interrupt_exist_connections`** (`bool`)：节点降级或手动切换时是否主动中断其现有活动连接。
- **`disable_udp`** (`bool`)：是否禁止通过该组转发 UDP 流量。
- **`prefer_asn`** (`bool`)：是否优先基于目标 ASN 维度的自适应特征学习与选路。
- **`use_lightgbm`** (`bool`)：是否启用 LightGBM 机器学习模型权重预测（未就绪时自动平滑降级）。
- **`collect_data`** (`bool`)：是否采集连接握手及传输特征样本写入训练集 CSV。
- **`sample_rate`** (`float64`)：训练样本采集比率（`0.0` ~ `1.0`）。
- **`max_failed_times`** (`int`)：判定单一节点异常阻断的最大连续失败阈值。默认 `5`。
- **`tolerance`** (`uint16`)：节点延迟排序容差阈值（毫秒）。
- **`policy_priority`** (`string`)：节点标签策略优先级权重微调表达式（如 `"hk:1.2;jp:1.0;us:0.8"`）。

#### 3. `smart-loadbalance` 出站参数（`"type": "smart-loadbalance"`）

继承 `smart` 出站的所有配置参数，并增加以下两个对象：

##### `balance`（区域池内节点分流配置）
- **`strategy`** (`string`)：区域池内连接分流策略。
  - `smart`（默认）：加权最小连接（结合节点质量与当前并发负载平滑调度）。
  - `least-connections`：绝对最小并发连接优先。
  - `round-robin`：节点标签字典序轮询。
  - `weighted-round-robin`：基于质量评分的平滑加权轮询。
  - `weighted-random`：基于质量评分的加权随机。
  - `random`：完全无偏随机选择。
  - `consistent-hashing`：基于目标特征的最高随机权重哈希（Rendezvous Hashing）。
- **`affinity`** (`string`)：连接会话粘性保持维度。
  - `none`（默认）：关闭亲和性，逐连接独立调度。
  - `target`：基于完整访问目标（域名或 IP）保持。
  - `site`：基于顶级主域名（eTLD+1）保持。
  - `source`：基于客户端源 IP 保持。
  - `source-site`：基于客户端源 IP 与顶级主域名联合保持。
- **`affinity_ttl`** (`Duration`)：会话保持粘性记录的有效期。默认 `10m`。
- **`max_nodes`** (`int`)：同一区域池内同时参与分流的最大节点并发数量上限。
- **`min_quality`** (`float64`)：允许参与分流的节点最低评分质量阈值比率（相对于池内最高分节点）。默认 `0.5`。
- **`max_connections_per_node`** (`int`)：单节点允许承载的活跃连接数软上限。

##### `region`（跨区域调度与划分配置）
- **`mode`** (`string`)：跨区域决策模式。
  - `auto`（默认）：基于各区域综合质量自动学习选路并附带切换防抖。
  - `destination`：根据目标网站所属国别地理位置智能匹配。
  - `priority`：严格依照 `priority` 列表顺序逐级匹配可用区域。
  - `off`：完全关闭区域划分，所有节点合并为全局单一池分流。
- **`priority`** (`string[]`)：区域代码首选优先级列表（如 `["HK", "JP", "US"]`）。
- **`allow`** (`string[]`)：允许访问的区域代码白名单。
- **`deny`** (`string[]`)：禁用的区域代码黑名单。
- **`weights`** (`map[string]float64`)：各区域评分的基准乘数加权映射。
- **`fallback`** (`string`)：主选区域失效时的回退策略，可选 `auto`、`priority`、`none`。
- **`min_nodes`** (`int`)：判定一个区域池有效所需的最少健康节点数。默认 `1`。
- **`sticky`** (`Duration`)：目标绑定区域的粘性保持时长。默认 `30m`。
- **`switch_margin`** (`float64`)：区域质量优胜切换阈值比率（仅当新区域质量超出原区域该比例时才允许漂移）。默认 `0.25`。
- **`unknown`** (`string`)：未能识别归属区域的节点处理方式，可选 `keep`（保留至未知池）、`exclude`（直接丢弃）或填入指定区域代码强制归类。
- **`rules`** (`SmartRegionRule[]`)：手动节点区域归类规则列表。
  - `region` (`string`)：归属的目标区域代码。
  - `name` (`string`)：该区域的别名名称。
  - `match` (`Regexp`)：用于匹配节点标签的正则表达式。
  - `outbounds` (`string[]`)：显式指定归属该区域的节点标签列表。
- **`destination`** (`SmartRegionDestinationOptions`)：目标国别识别行为参数。
  - `map` (`map[string][]string`)：强制映射规则，将指定国家代码映射至特定候选区域列表。
  - `disable_tld` (`bool`)：是否禁用从国家顶级域名（如 `.jp`）推导目标国别。
  - `disable_resolve` (`bool`)：是否禁用通过异步 DNS 解析 IP 反查 Country MMDB 推导目标国别。
- **`detect`** (`SmartRegionDetectOptions`)：节点出口落地国别探测机制。
  - `disable_name` (`bool`)：是否禁用通过节点标签名称推导区域。
  - `exit` (`string`)：出口落地探测策略，可选 `fallback`、`prefer`、`off`。
  - `exit_url` (`string`)：出口 IP 探测接口 URL。默认为 `"https://www.cloudflare.com/cdn-cgi/trace"`。
  - `exit_ttl` (`Duration`)：出口探测结果缓存寿命。默认 `24h`。
  - `exit_timeout` (`Duration`)：单次出口探测超时时长。默认 `8s`。
  - `exit_concurrency` (`int`)：探测并发工作协程数。默认 `4`。
- **`probe`** (`SmartRegionProbeOptions`)：热点目标主动跨区域测速配置。
  - `disabled` (`bool`)：是否禁用区域主动探测。
  - `interval` (`Duration`)：探测执行周期。默认 `10m`。
  - `targets` (`int`)：纳入评估的高频热点目标数量上限。默认 `6`。
  - `regions` (`int`)：每次参与对比测试的候选区域数量。默认 `5`。
- **`outbounds`** (`SmartRegionOutboundsOptions`)：自动派生区域子出站组配置。
  - `enabled` (`bool`)：是否自动生成子出站。
  - `regions` (`string[]`)：显式需要派生出站的区域代码列表。
  - `auto` (`bool`)：是否为所有检测到的有效区域均自动生成出站。
  - `tag` (`string`)：派生出站标签命名模板（支持 `{group}`、`{region}`、`{name}`、`{name_en}`、`{flag}` 占位符）。
  - `fallback` (`bool`)：派生出站区域全灭时是否允许回退至父级负载均衡组。
  - `members` (`string`)：成员分配模式，可选 `regions` 或 `nodes`。

#### 4. `smart-region` 出站参数（`"type": "smart-region"`）

用于手动声明挂载于指定 `smart-loadbalance` 之下的特定区域代理出站。

- **`group`** (`string`)：关联的父级 `smart-loadbalance` 出站组标签。必填。
- **`region`** (`string`)：当前出站绑定的固定区域代码（如 `"HK"`、`"US"`）。必填。
- **`fallback`** (`bool`)：当该区域池内节点全部失效时，是否允许回退到父级组继续调度。默认 `false`。

---

### 配置示例

```json
{
  "experimental": {
    "smart": {
      "path": "smart.db",
      "lightgbm": {
        "model_path": "smart/smart_lgbm_model.bin",
        "auto_update": true,
        "url": "[https://github.com/vernesong/sing-box-smart-models/releases/latest/download/smart_lgbm_model.bin](https://github.com/vernesong/sing-box-smart-models/releases/latest/download/smart_lgbm_model.bin)",
        "update_interval": "168h",
        "download_detour": "美国节点"
      },
      "collector": {
        "path": "smart/weight_data.csv",
        "size_limit_mb": 10,
        "max_files": 5
      },
      "geox": {
        "enabled": true,
        "geoip": {
          "url": "[https://github.com/SagerNet/sing-geoip/releases/latest/download/geoip.db](https://github.com/SagerNet/sing-geoip/releases/latest/download/geoip.db)",
          "path": "smart/geoip.db"
        },
        "geosite": {
          "url": "[https://github.com/SagerNet/sing-geosite/releases/latest/download/geosite.db](https://github.com/SagerNet/sing-geosite/releases/latest/download/geosite.db)",
          "path": "smart/geosite.db"
        },
        "mmdb": {
          "url": "[https://raw.githubusercontent.com/alecthw/mmdb_china_ip_list/release/Country.mmdb](https://raw.githubusercontent.com/alecthw/mmdb_china_ip_list/release/Country.mmdb)",
          "path": "smart/country.mmdb"
        },
        "asn": [
          {
            "url": "[https://raw.githubusercontent.com/P3TERX/GeoLite.mmdb/download/GeoLite2-ASN.mmdb](https://raw.githubusercontent.com/P3TERX/GeoLite.mmdb/download/GeoLite2-ASN.mmdb)",
            "path": "smart/GeoLite2-ASN.mmdb"
          }
        ],
        "auto_update": true,
        "update_interval": "24h",
        "download_detour": "美国节点"
      }
    }
  },
  "outbounds": [
    {
      "type": "smart",
      "tag": "smart-auto",
      "outbounds": [
        "hk-01",
        "hk-02",
        "jp-01",
        "us-01"
      ],
      "providers": [
        "provider-1"
      ],
      "include": "(?i)专线|BGP",
      "exclude": "(?i)剩余|过期",
      "use_all_providers": false,
      "url": "[https://www.gstatic.com/generate_204](https://www.gstatic.com/generate_204)",
      "interval": "3m",
      "expected_status": "204",
      "interrupt_exist_connections": false,
      "disable_udp": false,
      "prefer_asn": true,
      "use_lightgbm": true,
      "collect_data": true,
      "sample_rate": 1.0,
      "max_failed_times": 5,
      "tolerance": 50,
      "policy_priority": "hk:1.2;jp:1.0;us:0.8"
    },
    {
      "type": "smart-loadbalance",
      "tag": "smart-lb",
      "outbounds": [
        "hk-01",
        "hk-02",
        "jp-01",
        "us-01"
      ],
      "providers": [
        "provider-1"
      ],
      "include": ".*",
      "exclude": "",
      "use_all_providers": false,
      "url": "[https://www.gstatic.com/generate_204](https://www.gstatic.com/generate_204)",
      "interval": "3m",
      "expected_status": "200-299/204",
      "interrupt_exist_connections": false,
      "disable_udp": false,
      "prefer_asn": true,
      "use_lightgbm": true,
      "collect_data": true,
      "sample_rate": 1.0,
      "max_failed_times": 5,
      "tolerance": 50,
      "policy_priority": "",
      "balance": {
        "strategy": "smart",
        "affinity": "site",
        "affinity_ttl": "10m",
        "max_nodes": 4,
        "min_quality": 0.5,
        "max_connections_per_node": 100
      },
      "region": {
        "mode": "destination",
        "priority": [
          "HK",
          "JP",
          "US"
        ],
        "allow": [
          "HK",
          "JP",
          "US"
        ],
        "deny": [
          "RU",
          "IR"
        ],
        "weights": {
          "HK": 1.2,
          "JP": 1.0,
          "US": 0.8
        },
        "fallback": "auto",
        "min_nodes": 1,
        "sticky": "30m",
        "switch_margin": 0.25,
        "unknown": "keep",
        "rules": [
          {
            "region": "HK",
            "name": "Hong Kong",
            "match": "(?i)HK|HongKong|香港",
            "outbounds": [
              "hk-01",
              "hk-02"
            ]
          },
          {
            "region": "JP",
            "name": "Japan",
            "match": "(?i)JP|Japan|东京",
            "outbounds": [
              "jp-01"
            ]
          },
          {
            "region": "US",
            "name": "United States",
            "match": "(?i)US|UnitedStates|美国",
            "outbounds": [
              "us-01"
            ]
          }
        ],
        "destination": {
          "map": {
            "HK": [
              "HK"
            ],
            "JP": [
              "JP"
            ],
            "US": [
              "US"
            ]
          },
          "disable_tld": false,
          "disable_resolve": false
        },
        "detect": {
          "disable_name": false,
          "exit": "fallback",
          "exit_url": "[https://www.cloudflare.com/cdn-cgi/trace](https://www.cloudflare.com/cdn-cgi/trace)",
          "exit_ttl": "24h",
          "exit_timeout": "8s",
          "exit_concurrency": 4
        },
        "probe": {
          "disabled": false,
          "interval": "10m",
          "targets": 6,
          "regions": 5
        },
        "outbounds": {
          "enabled": true,
          "regions": [
            "HK",
            "JP",
            "US"
          ],
          "auto": true,
          "tag": "{group}-{region}",
          "fallback": true,
          "members": "regions"
        }
      }
    },
    {
      "type": "smart-region",
      "tag": "smart-region-us",
      "group": "smart-lb",
      "region": "US",
      "fallback": true
    }
  ]
}
```

---

## 13. 支持 AnyX 代理协议和幻影 TLS（PTLS）

### AnyX 代理协议

基于 AnyTLS 扩展重构的多路复用代理协议。现已解除对 TLS 的强依赖，支持纯 TCP、V2Ray 传输层、Shadowsocks 内层流加密、动态流填充、连接复用控制以及 PseudoVPN 转发器。

#### 特性说明

- **支持传输层解耦**：支持 V2Ray 传输层（`ws`、`xhttp`、`grpc`、`http` 等）。
- **内层加密**：支持在传输层上挂载 Shadowsocks 加密层（支持传统 AEAD 与 Shadowsocks-2022 算法）。
- **默认策略**：默认仅开启上行填充以及连接复用。
- **支持 PseudoVPN 转发器**：支持在 AnyX 物理会话中复用专属命令帧透传三层 IP 数据包（TCP/ICMP），具备客户端 1:1 NAT、服务端双栈自动编址与粘性保留、无状态传输、TCP MSS 自动钳制以及 UDP 顶层旁路隔离。（只能运行在 `pre-match` 阶段）

#### 内层加密对象（`encryption`）

入站与出站共用相同的 `encryption` 结构，留空或 `method` 为 `"none"` 时不启用内层加密：
- **`method`** (`string`)：加密算法名称。
  - 无加密：`none`。
  - 传统 AEAD：`aes-128-gcm`、`aes-192-gcm`、`aes-256-gcm`、`chacha20-ietf-poly1305`、`xchacha20-ietf-poly1305`。
  - Shadowsocks-2022：`2022-blake3-aes-128-gcm`、`2022-blake3-aes-256-gcm`、`2022-blake3-chacha20-poly1305`。
- **`password`** (`string`)：加密密钥。传统 AEAD 支持任意字符串；2022 系列需填入对应长度的 Base64 编码密钥（16 字节或 32 字节）。

#### 入站参数（`"type": "anyx"`）

- **`users`** (`AnyXUser[]`)：授权用户列表。
  - `name` (`string`)：用户名标识（用于日志记录与上下文标识）。
  - `password` (`string`)：用户认证密码。
- **`encryption`** (`AnyXEncryptionOptions`)：内层 Shadowsocks 会话加密配置。
- **`padding_scheme`** (`string[]`)：服务端下发并执行的流量填充策略。
  - `["off"]`：关闭填充。
  - `["auto"]`：每次启动时随机生成填充脚本。
  - 自定义规则数组：如 `["stop=8", "0=30-30", "1=100-200", "2=300-400,c,500-600"]`。
- **`padding_scheme_interval`** (`Duration`)：可以设置更新自动生成填充策略的间隔，会在这个间隔的70%-130%中随机选一个时间节点来生成。
- **`padding_limit`** (`int`)：单次握手前置填充及 `waste` 垃圾帧允许的最大字节阈值。超出此阈值服务端将直接断开连接以防御慢速耗尽攻击。
- **`fallback`** (`ServerOptions`)：默认回落目标地址，包含 `server`（支持 IP、域名或 UDS 路径）与 `server_port`。当首包认证失败时触发。
- **`fallback_for_alpn`** (`map[string]ServerOptions`)：按 TLS ALPN 协议匹配的特定回落目标映射表（仅在启用入站 TLS 时生效）。
- **`tls`** (`InboundTLSOptions`)：入站 TLS / REALITY / PHANTOM 配置（可选，不启用时为明文 TCP 接入）。
- **`transport`** (`V2RayTransportOptions`)：入站 V2Ray 传输层配置（可选，支持 `ws`、`xhttp`、`grpc`、`http`、`quic`）。
- **`pseudo_vpn`** (`AnyXPseudoVPNInboundOptions`)：服务端 PseudoVPN 三层网络服务配置。
  - `enabled` (`bool`)：是否启用服务端 PseudoVPN 服务。
  - `interface_name` (`string`)：服务端系统 TUN 网卡名称，留空默认为 `"anyx-tun"`。
  - `address` (`Prefix[]`)：服务端虚拟子网地址列表，最多允许 1 个 IPv4 与 1 个 IPv6 网段（如 `["100.64.0.1/24", "fd00::1/64"]`）。
  - `mtu` (`uint32`)：服务端 TUN 网卡 MTU，默认 `1400`。
  - `lease_duration` (`Duration`)：客户端虚拟 IP 租约有效时长，默认 `72h`（3 天）。
  - `tcp_mss_clamping` (`bool`)：是否对进出网卡的 TCP SYN 报文开启 MSS 自动钳制。默认 `true`。

#### 出站参数（`"type": "anyx"`）

- **`password`** (`string`)：连接服务端认证使用的密码。
- **`client_metadata`** (`string`)：握手中上报的客户端版本标识。不填默认为 `"anyx sing-box/<version>"`；显式设为空字符串 `""` 时则不上报该字段。
- **`encryption`** (`AnyXEncryptionOptions`)：内层 Shadowsocks 会话加密配置（需与服务端一致）。
- **`padding_scheme`** (`string[]`)：客户端初始上行填充策略。支持 `["auto"]`、`["off"]` 或自定义规则数组。当接收到服务端下发的填充方案后会动态同步。
- **`padding_scheme_interval`** (`string`)：可以设置更新自动生成填充策略的间隔，会在这个间隔的70%-130%中随机选一个时间节点来生成。
- **`disable_reuse`** (`bool`)：是否禁用底层物理会话的多路复用。设为 `true` 时每个代理流独占一条物理连接并在流结束后即刻销毁，不进入连接池。
- **`idle_session_min_timeout`** (`Duration`)：连接池内空闲会话的最小存活超时时间。默认 `30s`（`disable_reuse: true` 时失效）。
- **`idle_session_timeout`** (`Duration`)：连接池内空闲会话的最大存活超时时间。默认 `30s`（`disable_reuse: true` 时失效）。
- **`min_idle_session`** (`int`)：连接池保持常驻保活的最少空闲物理会话数量。默认 `0`（`disable_reuse: true` 时失效）。
- **`tls`** (`OutboundTLSOptions`)：出站 TLS / REALITY / PHANTOM 配置（可选，不启用时使用明文拨号）。
- **`transport`** (`V2RayTransportOptions`)：出站 V2Ray 传输层配置（可选，支持 `ws`、`xhttp`、`grpc`、`http`、`quic`）。
- **`pseudo_vpn`** (`AnyXPseudoVPNOutboundOptions`)：客户端 PseudoVPN 三层直通配置。
  - `enabled` (`bool`)：是否启用客户端 PseudoVPN 模式。
  - `mtu` (`uint32`)：客户端虚拟 MTU，默认 `1400`。
  - `tcp_mss_clamping` (`bool`)：是否自动钳制出站 TCP SYN 报文的 MSS 选项，默认 `true`。
  - `udp` (`string`)：客户端三层 UDP 报文处理策略。可选值：
    - `drop`（默认）：在客户端本地网卡直接丢弃，不进入 AnyX 隧道。
    - `reject`：在本地构造 ICMP Port Unreachable 差错报文反弹回本地操作系统，不进入 AnyX 隧道。
    - `transparent`：旁路放行交还四层规则引擎（如分流走 UoT 或常规代理）。

#### Provider参数 （也会覆写 `anyx` 中的相应参数）
- **`override_anytls.use_anyx`** (`bool`)：是否将将 `anytls` 节点转换成 `anyx` 节点。
- **`override_anytls.disable_reuse`** (`bool`)：覆写客户端连接复用开启状态。
- **`override_anytls.client_metadata`** (`string`)：覆写客户端元数据。
- **`override_anytls.padding_scheme`** (`string`)：覆写客户端的填充策略。
- **`override_anytls.padding_scheme_interval`** (`Duration`)：覆写客户端的填充策略更新间隔。
- **`override_anytls.idle_session_min_timeout`** (`string`)：覆写客户端的最小空闲连接存活时间。
- **`override_anytls.idle_session_timeout`** (`string`)：覆写客户端的最大空闲连接存活时间。
- **`override_anytls.min_idle_session`** (`string`)：覆写客户端的最小空闲连接数量。
- **`override_anytls.pseudo_vpn.enabled`** (`bool`)：覆写客户端 PseudoVPN 开启状态。
- **`override_anytls.pseudo_vpn.mtu`** (`uint32`)：覆写客户端 PseudoVPN MTU。
- **`override_anytls.pseudo_vpn.tcp_mss_clamping`** (`bool`)：覆写客户端 TCP MSS 钳制开关。
- **`override_anytls.pseudo_vpn.udp`** (`string`)：覆写客户端 UDP 策略（`drop`、`reject`、`transparent`）。

### 幻影 TLS (PTLS) 

本实现的灵感来源于 ECH 与 Reality 。
在标准 TLS 1.3 握手层实现基于预共享密钥（PSK）的零特征隐蔽认证与动态拟态证书签发。同时支持 TLS 与 QUIC 。

> - 对于 Naiveproxy ，只有 TLS 支持 PTLS ，而 QUIC 不支持。由于连接迁移的缘故，在 QUIC 上启用 PTLS 这一行为本身就不够拟真，与 Naiveproxy 的设计哲学相悖，故没有添加支持。

#### 特性说明

- **隐蔽会话认证**：利用 `SessionID` 交织注入认证标签，在 DPI 视角下呈现为纯随机熵，且满足标准 TLS 1.3 回显规范。
- **动态 CA 签发与 DER 填充**：支持使用私有 Root CA 在内存中动态签发叶子证书，并通过自定义 X.509 扩展将证书 DER 物理体积精确填充至指定大小，拟态目标 CDN 证书链长度特征。同时支持证书到期前（剩余 1/3 周期）后台自动无感轮转。
- **泛域名与路由解耦**：支持独立指定动态证书签发域名列表（含泛域名），与外层传输层 `server_name` 解耦；外层 `server_name` / `server_names` 均支持 RFC 6125 单级泛域名通配符匹配。
- **零泄漏门禁与限流回落**：开启未知 SNI 拒绝时直接切断非白名单连接；认证失败、时钟漂移超限或重放流量自动无损重放首包并回落至目标后端，内置 QPS 限频与 QoS 带宽限制。

#### 入站参数（位于 `inbound.tls.phantom`）

- **`enabled`** (`bool`)：是否启用 幻影 TLS。
- **`password`** (`string` | `string[]`)：预共享密钥（PSK）。支持 64 位 Hex、Base64（含 URL-Safe）或任意明文口令（自动经 30000 次 PBKDF2-HMAC-SHA256 派生为 32 字节密钥）。支持单字符串或密钥列表按序校验。必填。
- **`ca_certificate`** (`string` | `string[]`)：动态 CA 签发模式下的根证书 PEM 文本内容（优先级高于外层静态证书）。
- **`ca_certificate_path`** (`string`)：动态 CA 签发模式下的根证书文件路径。
- **`ca_key`** (`string` | `string[]`)：动态 CA 签发模式下的根证书私钥 PEM 文本内容。
- **`ca_key_path`** (`string`)：动态 CA 签发模式下的根证书私钥文件路径。
- **`certificate_domains`** (`string` | `string[]`)：动态证书签发专属 SAN 域名列表（支持泛域名如 `*.example.com`），首项作为证书 `CommonName`。留空时默认回退沿用外层 `tls.server_name` 与 `tls.server_names`。
- **`certificate_validity`** (`Duration`)：动态签发叶子证书的有效期。默认值为 `2160h`（90 天）。
- **`leaf_type`** (`string`)：叶子证书类型，应和伪装目标相同，可选 `rsa` 或 `ecdsa` 。(仅支持 `RSA 2048` 或 `ECDSA NIST P-256` )
- **`leaf_der_size`** (`int`)：生成动态证书的叶子证书 DER 二进制编码的大小。
- **`chain_der_size`** (`int`)：生成动态证书全证书链 DER 二进制编码的大小。
- **`target_entropy`** (`float`)：伪装目标的香农信息熵的值，范围是 `5.5` 到 `7.85`，默认值是 ``7.4 。
- **`reject_unknown_sni`** (`bool`)：是否直接拒绝未命中外层 `server_name` / `server_names` 准入列表的 SNI 请求（与外层 `tls.reject_unknown_sni` 等效联动）。开启后未知 SNI 直接关闭连接，不进入回落。默认值为 `false`。
- **`time_tolerance`** (`Duration`)：客户端认证时间戳允许的最大正负时钟偏移窗口。默认值为 `30s`。
- **`replay_cache_size`** (`int`)：防重放滤波器缓存槽位上限。默认值为 `65536`。
- **`handshake_timeout`** (`Duration`)：PTLS 服务端握手超时时间。留空时继承外层 `tls.handshake_timeout`，均未设置时默认为 `15s`。
- **`fallback`** (`InboundPTLSFallbackOptions`)：认证未通过时的回落转发配置。
  - `enabled` (`bool`)：是否启用回落。不填或为 `true` 时启用；设为 `false` 时认证失败直接关闭连接。
  - `server` (`string`)：回落目标地址，支持 IP、域名或 UDS 路径。留空时默认取外层 `server_name`。
  - `server_port` (`uint16`)：回落目标端口。留空时默认为 `443`（当 `server` 为 UDS 路径时自动失效）。
  - `qos` (`string`)：回落连接的双向带宽速率限制（如 `"10mb/s"`、`"50kb/s"`）。留空时不限速。
  - `qps` (`int`)：每秒最大允许触发回落的新建连接数。留空或 `<= 0` 时不限制。
  - `timeout` (`Duration`)：回落连接拨号与无数据传输的空闲超时时间。默认值为 `10s`。

#### 出站参数（位于 `outbound.tls.phantom`）

- **`enabled`** (`bool`)：是否启用 幻影 TLS。
- **`password`** (`string`)：预共享密钥（PSK），格式同服务端，需与服务端配置的密钥匹配。必填。
- **`handshake_timeout`** (`Duration`)：客户端握手超时时间。留空时继承外层 `tls.handshake_timeout`，均未设置时默认为 `15s`。
- **`utls`** (`OutboundUTLSOptions`)：支持utls，不建议开启。

> **使用注意**：
> - 客户端必须在外层 `outbound.tls` 中通过 `certificate` 或 `certificate_path` 加载服务端对应的自签 Root CA 证书公钥以完成标准链式验签，无需开启 `insecure`。
> - 若服务端未配置 `ca_certificate*` 与 `ca_key*`，则自动降级为静态证书模式，直接读取外层 `inbound.tls` 的 `certificate` / `certificate_path` 与 `key` / `key_path`。
> - 有关 `leaf_type` `leaf_der_size` `chain_der_size` `target_entropy` 四个参数的获取，可以选择使用命令 `sing-box tools inspect-cert target.com:443` 的方式来分析目标网站的证书。

### 配置示例

#### 服务端配置示例

```json
{
  "inbounds": [
    {
      "type": "anyx",
      "tag": "anyx-in",
      "listen": "::",
      "listen_port": 443,
      "users": [
        {
          "name": "user-01",
          "password": "your-auth-password-01"
        },
        {
          "name": "user-02",
          "password": "your-auth-password-02"
        }
      ],
      "encryption": {
        "method": "2022-blake3-aes-128-gcm",
        "password": "your-ss-password"
      },
      "padding_scheme": "off",
      "padding_limit": 2000,
      "fallback": {
        "server": "127.0.0.1",
        "server_port": 8080
      },
      "fallback_for_alpn": {
        "h2": {
          "server": "127.0.0.1",
          "server_port": 8081
        },
        "http/1.1": {
          "server": "127.0.0.1",
          "server_port": 8080
        }
      },
      "pseudo_vpn": {
        "enabled": true,
        "interface_name": "anyx-tun",
        "address": [
          "100.64.0.1/24",
          "fd00::1/64"
        ],
        "mtu": 1400,
        "lease_duration": "72h",
        "tcp_mss_clamping": true
      },
      "tls": {
        "enabled": true,
        "server_name": "example.com",
        "server_names": [
          "*.example.com",
          "example.com"
        ],
        "min_version": "1.3",
        "max_version": "1.3",
        "alpn": [
          "h2",
          "http/1.1"
        ],
        "reject_unknown_sni": true,
        "handshake_timeout": "15s",
        "phantom": {
          "enabled": true,
          "password": [
            "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
            "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
          ],
          "ca_certificate": [],
          "ca_certificate_path": "/etc/sing-box/cert/ca.crt",
          "ca_key": [],
          "ca_key_path": "/etc/sing-box/cert/ca.key",
          "certificate_domains": [
            "*.example.com",
            "example.com"
          ],
          "certificate_validity": "2160h",
          "leaf_type": "rsa",
          "leaf_der_size": 1500,
          "chain_der_size": 3000,
          "target_entropy": 7.4,
          "reject_unknown_sni": true,
          "time_tolerance": "30s",
          "replay_cache_size": 65536,
          "handshake_timeout": "10s",
          "fallback": {
            "enabled": true,
            "server": "example.com",
            "server_port": 443,
            "qos": "10mb/s",
            "qps": 10,
            "timeout": "10s"
          }
        }
      },
      "transport": {
        "type": "xhttp",
        "mode": "stream-up",
        "host": [
          "your-domain.com"
        ],
        "path": "/anyx-path"
      }
    }
  ]
}
```

#### 客户端配置示例

```json
{
  "outbounds": [
    {
      "type": "anyx",
      "tag": "anyx-out",
      "server": "your-domain.com",
      "server_port": 443,
      "password": "your-auth-password-01",
      "client_metadata": "anyx-client/1.0",
      "encryption": {
        "method": "2022-blake3-aes-128-gcm",
        "password": "your-ss-password"
      },
      "padding_scheme": "auto",
      "disable_reuse": false,
      "idle_session_check_interval": "30s",
      "idle_session_timeout": "30s",
      "min_idle_session": 1,
      "pseudo_vpn": {
        "enabled": true,
        "mtu": 1400,
        "tcp_mss_clamping": true,
        "udp": "drop"
      },
      "tls": {
        "enabled": true,
        "server_name": "node1.example.com",
        "min_version": "1.3",
        "max_version": "1.3",
        "alpn": [
          "h2",
          "http/1.1"
        ],
        "certificate_path": "/etc/sing-box/cert/ca.crt",
        "handshake_timeout": "15s",
        "phantom": {
          "enabled": true,
          "password": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
          "handshake_timeout": "10s"
        }
      },
      "transport": {
        "type": "xhttp",
        "mode": "stream-up",
        "host": [
          "your-domain.com"
        ],
        "path": "/anyx-path"
      }
    }
  ]
}
```

#### Provider配置
```json
{
  "providers": [
    {
      "tag": "provider1",
      "type": "remote",
      "url": "your_provier_url",
      "path": "./provider1.json",
      "override_anytls": {
        "client_metadata": "anytls/0.0.13",
        "padding_scheme_interval": "30m",
        "idle_session_min_timeout": "30s",
        "idle_session_timeout": "60s",
        "min_idle_session": 5,
        "pseudo_vpn": {
          "enabled": true,
          "mtu": 1400,
          "tcp_mss_clamping": true,
          "udp": "drop"
        }
      }
    }
  ]
}
```

> - 在服务端开启了 `PseudoVPN` 后，通常还要设置转发和防火墙才能正常运行。

### 服务端还需要进行的额外配置

#### IPv4 运行时设置

```bash
sudo sysctl -w net.ipv4.ip_forward=1
sudo sysctl -w net.ipv4.conf.all.rp_filter=2
sudo sysctl -w net.ipv4.conf.default.rp_filter=2
sudo sysctl -w net.ipv4.conf.anyx-tun.rp_filter=2
```

#### IPv6 运行时设置

```bash
sudo sysctl -w net.ipv6.conf.all.forwarding=1
sudo sysctl -w net.ipv6.conf.default.forwarding=1
sudo sysctl -w net.ipv6.conf.anyx-tun.forwarding=1
sudo sysctl -w net.ipv6.conf.all.accept_ra=2
sudo sysctl -w net.ipv6.conf.default.accept_ra=2
```

#### IPv4 生效规则

```bash
# 1. 放行访问服务端自身服务 (使客户端能够经由虚拟链路访问 VPS 本地业务)
sudo iptables -I INPUT 1 -i anyx-tun -j ACCEPT
# 2. 放行公网转发 (入站流量与已建立连接的回程状态追踪)
sudo iptables -I FORWARD 1 -i anyx-tun -j ACCEPT
sudo iptables -I FORWARD 2 -o anyx-tun -m state --state RELATED,ESTABLISHED -j ACCEPT
# 3. 出站 NAT 源地址伪装 (匹配整个 /24 虚拟网段，排除发往虚拟子网内部的流量)
sudo iptables -t nat -I POSTROUTING 1 -s 100.64.0.0/24 ! -d 100.64.0.0/24 -j MASQUERADE
```

#### IPv6 生效规则

```bash
# 1. 放行访问服务端自身服务
sudo ip6tables -I INPUT 1 -i anyx-tun -j ACCEPT
# 2. 放行公网转发 (入站流量与已建立连接的回程状态追踪)
sudo ip6tables -I FORWARD 1 -i anyx-tun -j ACCEPT
sudo ip6tables -I FORWARD 2 -o anyx-tun -m state --state RELATED,ESTABLISHED -j ACCEPT
# 3. 出站 NAT 源地址伪装 (对 fd00::1/64 发往外部网络的报文执行 MASQUERADE)
sudo ip6tables -t nat -I POSTROUTING 1 -s fd00::1/64 ! -d fd00::1/64 -j MASQUERADE
```

---

## 附录一 vless 完整配置及参数介绍

### 配置参数

#### 1. 基础传输参数（位于 `inbound.transport` / `outbound.transport`）

- **`type`** (`string`)：必填，固定为 `"xhttp"`。
- **`host`** (`string` | `string[]`)：HTTP 请求的 Host 标头。支持填入数组，客户端每次拨号时随机选取其一。
- **`path`** (`string`)：HTTP 请求路径，支持直接附带 Query 参数（如 `"/path?query=1"`）。
- **`mode`** (`string`)：传输模式。可选 `"auto"`（默认）、`"packet-up"`、`"stream-up"`、`"stream-one"`。
- **`headers`** (`map[string]string` | `map[string][]string`)：自定义 HTTP 请求标头（禁止包含 `Host`）。
- **`user_agent`** (`string`)：浏览器伪装扩展。可选 `"chrome"`（默认）、`"firefox"`、`"safari"`、`"edge"`、`"curl"`、`"golang"`，配置后自动套用对应浏览器的完整伪装 Header 集合；填入其他字符串则等价于在 `headers` 中设置 `User-Agent`。
- **`x_padding_bytes`** (`int` | `string`)：单次请求随机填充字节数或范围。默认值为 `"100-1000"`。
- **`x_padding_obfs_mode`** (`bool`)：是否启用自定义 Padding 混淆模式。默认 `false`。
- **`x_padding_key`** (`string`)：Padding 混淆放置于非默认位置时的参数键名。
- **`x_padding_header`** (`string`)：Padding 放置于 Header 时的自定义标头名。
- **`x_padding_placement`** (`string`)：Padding 放置位置（如 `"header"`、`"query"`、`"cookie"` 等）。
- **`x_padding_method`** (`string`)：Padding 内容生成方法（如 `"tokenish"`、`"repeat-x"` 等）。
- **`uplink_http_method`** (`string`)：上行数据请求使用的 HTTP 方法。默认 `"POST"`。
- **`session_placement`** (`string`)：Session ID 放置位置。可选 `"path"`（默认）、`"query"`、`"header"`、`"cookie"`。
- **`session_key`** (`string`)：当 `session_placement` 非 `"path"` 时对应的键名。
- **`session_id_table`** (`string`)：自定义生成 Session ID 的字符集映射表。
- **`session_id_length`** (`int` | `string`)：自定义生成的 Session ID 长度或范围。
- **`seq_placement`** (`string`)：`packet-up` 模式下数据包序列号（Seq）的放置位置。可选 `"path"`（默认）、`"query"`、`"header"`、`"cookie"`。
- **`seq_key`** (`string`)：当 `seq_placement` 非 `"path"` 时对应的键名。
- **`uplink_data_placement`** (`string`)：上行载荷数据放置位置（如 `"body"`、`"header"`、`"cookie"`）。默认 `"body"`。
- **`uplink_data_key`** (`string`)：当 `uplink_data_placement` 非 `"body"` 时对应的键名。
- **`uplink_chunk_size`** (`int` | `string`)：上行数据分片大小或范围（字节）。
- **`no_grpc_header`** (`bool`)：在流模式下是否禁用 gRPC 帧头封装。默认 `false`。
- **`no_sse_header`** (`bool`)：下行流响应是否禁用 `text/event-stream` (SSE) 标头。默认 `false`。
- **`sc_max_each_post_bytes`** (`int` | `string`)：`packet-up` 模式下单次 POST 请求的最大字节数或范围。默认 `1000000`。
- **`sc_min_posts_interval_ms`** (`int` | `string`)：`packet-up` 模式下连续两次 POST 请求的最小间隔毫秒数或范围。
- **`sc_max_buffered_posts`** (`int64`)：服务端允许缓冲的最大乱序 POST 数据包数量。默认 `30`。
- **`sc_stream_up_server_secs`** (`int` | `string`)：`stream-up` 模式下服务端维持上行流的超时秒数或范围。
- **`server_max_header_bytes`** (`int32`)：服务端允许接收的最大 HTTP 请求头字节数上限。
- **`quic_congestion`** (`string`)：XHTTP/3（`tls.alpn` 包含 `"h3"`）的 QUIC 拥塞控制算法。可选 `"bbr"`（默认）、`"reno"`、`"force-brutal"`。
- **`quic_up`** (`uint64`)：当 `quic_congestion` 为 `"force-brutal"` 时的上行固定发送带宽（单位 bytes/s，最低 `65536`）。
- **`xmux`** (`V2RayXHTTPXmuxOptions`)：多路复用连接池配置对象。
- **`download_settings`** (`V2RayXHTTPDownloadOptions`)：仅客户端出站有效，用于配置上下行分离的下行独立参数。

#### 2. `xmux` 连接池参数（位于 `transport.xmux` 或 `download_settings.xmux`）

全部字段留空或为零值时，默认启用 `max_connections=3`、`h_max_request_times="600-900"`、`h_max_reusable_secs="1800-3000"`。

- **`max_concurrency`** (`int` | `string`)：单条底层连接允许的最大并发流数量或范围。
- **`max_connections`** (`int` | `string`)：连接池维护的最大底层连接数量或范围。
- **`c_max_reuse_times`** (`int` | `string`)：单条底层连接允许被复用的最大次数或范围。
- **`h_max_request_times`** (`int` | `string`)：单条底层连接允许承载的最大 HTTP 请求次数或范围。
- **`h_max_reusable_secs`** (`int` | `string`)：单条底层连接的最大可复用存活时长（秒）或范围。
- **`h_keep_alive_period`** (`int64`)：底层连接心跳保活周期（秒）。`0` 为默认值（H2 为 `45`，H3 为 `10`），负数表示关闭。

#### 3. `download_settings` 下行分离参数（位于 `outbound.transport.download_settings`）

下行链路的参数不从上行配置继承（`server` / `server_port` 与全空的 `DialerOptions` 除外）：

- **`enabled`** (`bool`)：是否启用上下行分离。不填或为 `true` 时启用；设为 `false` 时忽略下行分离配置，回退为上下行共用上行链路。
- **`server`** (`string`)：下行目标服务器地址或域名。留空时沿用外层出站 `server`。
- **`server_port`** (`uint16`)：下行目标服务器端口。留空或为 `0` 时沿用外层出站 `server_port`。
- **`tls`** (`OutboundTLSOptions`)：下行链路独立的 TLS / REALITY 配置对象，结构与标准出站 `tls` 完全一致。
- **内嵌 `DialerOptions` 参数**：支持 `detour`、`bind_interface`、`inet4_bind_address`、`inet6_bind_address`、`protect_path`、`routing_mark`、`reuse_addr`、`connect_timeout`、`tcp_fast_open`、`tcp_multi_path`、`udp_fragment`、`domain_resolver`、`network_strategy`、`network_type`、`fallback_network_type`、`fallback_delay` 等全部标准拨号参数。当所有拨号字段均留空时，直接复用上行链路的拨号器。
- **内嵌 `V2RayXHTTPOptions` 参数**：支持除嵌套 `download_settings` 以外的所有上述第 1、2 节中的 XHTTP 传输参数与 `xmux` 参数。

#### 4. Provider 覆写参数（位于 `providers[].override_transport` 与 `override_tls`）

- **`override_transport.xhttp_download_enabled`** (`bool`)：批量覆写订阅节点中 `download_settings.enabled` 的开关状态。
- **`override_transport.xhttp_download_detour`** (`string`)：批量覆写订阅节点中 `download_settings.detour` 的下行前置出站标签。
- **`override_tls.reality.key_share`** (`string`)：同时覆写节点外层 `tls.reality.key_share` 与内层 `download_settings.tls.reality.key_share`。
- **`override_tls.reality.version`** (`string`)：同时覆写节点外层 `tls.reality.version` 与内层 `download_settings.tls.reality.version`。

#### 1. 服务端入站配置（Inbound）

```json
{
  "inbounds": [
    {
      "type": "vless",
      "tag": "vless-xhttp-in",
      "listen": "::",
      "listen_port": 443,
      "decryption": "YOUR_DEC",
      "users": [
        {
          "name": "user1",
          "uuid": "YOUR_UUID",
          "flow": "xtls-rprx-vision"
        }
      ],
      "tls": {
        "enabled": true,
        "server_name": "www.example.com",
        "alpn": [
          "h3",
          "h2",
          "http/1.1"
        ],
        "certificate_path": "/path/to/cert.crt",
        "key_path": "/path/to/private.key"
      },
      "transport": {
        "type": "xhttp",
        "host": [
          "www.example.com",
          "cdn.example.com"
        ],
        "path": "/xhttp",
        "mode": "auto",
        "headers": {
          "X-Custom-Server": "sing-box"
        },
        "x_padding_bytes": "100-1000",
        "x_padding_obfs_mode": false,
        "x_padding_key": "pad",
        "x_padding_header": "X-Pad",
        "x_padding_placement": "header",
        "x_padding_method": "tokenish",
        "uplink_http_method": "POST",
        "session_placement": "path",
        "session_key": "x_session",
        "session_id_table": "0123456789abcdef",
        "session_id_length": "16",
        "seq_placement": "path",
        "seq_key": "seq",
        "uplink_data_placement": "body",
        "uplink_data_key": "data",
        "uplink_chunk_size": "65536",
        "no_grpc_header": false,
        "no_sse_header": false,
        "sc_max_each_post_bytes": "1000000",
        "sc_min_posts_interval_ms": "10-50",
        "sc_max_buffered_posts": 30,
        "sc_stream_up_server_secs": "1800-3600",
        "server_max_header_bytes": 2097152,
        "xmux": {
          "max_concurrency": "16",
          "max_connections": "3",
          "c_max_reuse_times": "64",
          "h_max_request_times": "600-900",
          "h_max_reusable_secs": "1800-3000",
          "h_keep_alive_period": 45
        }
      }
    }
  ]
}
```

#### 2. 客户端出站配置（Outbound）

```json
{
  "outbounds": [
    {
      "type": "vless",
      "tag": "vless-xhttp-out",
      "server": "up.example.com",
      "server_port": 443,
      "uuid": "YOUR_UUID",
      "packet_encoding": "xudp",
      "flow": "xtls-rprx-vision",
      "encryption": "YOUR_ENC",
      "tls": {
        "enabled": true,
        "server_name": "up.example.com",
        "alpn": [
          "h2"
        ],
        "utls": {
          "enabled": true,
          "fingerprint": "chrome"
        }
      },
      "transport": {
        "type": "xhttp",
        "host": [
          "www.disney.com"
        ],
        "path": "/xhttp",
        "mode": "packet-up",
        "headers": {
          "X-Custom-Client": "sing-box"
        },
        "user_agent": "chrome",
        "x_padding_bytes": "100-1000",
        "x_padding_obfs_mode": false,
        "x_padding_key": "pad",
        "x_padding_header": "X-Pad",
        "x_padding_placement": "header",
        "x_padding_method": "tokenish",
        "uplink_http_method": "POST",
        "session_placement": "path",
        "session_key": "x_session",
        "session_id_table": "0123456789abcdef",
        "session_id_length": "16",
        "seq_placement": "path",
        "seq_key": "seq",
        "uplink_data_placement": "body",
        "uplink_data_key": "data",
        "uplink_chunk_size": "65536",
        "no_grpc_header": false,
        "no_sse_header": false,
        "sc_max_each_post_bytes": "1000000",
        "sc_min_posts_interval_ms": "10-50",
        "sc_max_buffered_posts": 30,
        "sc_stream_up_server_secs": "1800-3600",
        "server_max_header_bytes": 2097152,
        "quic_congestion": "bbr",
        "quic_up": 65536,
        "xmux": {
          "max_concurrency": "16",
          "max_connections": "3",
          "c_max_reuse_times": "64",
          "h_max_request_times": "600-900",
          "h_max_reusable_secs": "1800-3000",
          "h_keep_alive_period": 45
        },
        "download_settings": {
          "enabled": true,
          "server": "down.example.com",
          "server_port": 8443,
          "detour": "direct",
          "bind_interface": "eth0",
          "reuse_addr": true,
          "connect_timeout": "5s",
          "tcp_fast_open": true,
          "tcp_multi_path": true,
          "udp_fragment": true,
          "tls": {
            "enabled": true,
            "server_name": "www.disney.com",
            "utls": {
              "enabled": true,
              "fingerprint": "chrome"
            },
            "reality": {
              "enabled": true,
              "public_key": "YOUR_PUBLIC_KEY",
              "short_id": "YOUR_SHORT_ID",
              "key_share": "hybrid",
              "mldsa65_verify": "YOUR_MLDSA65_VERIFY_KEY",
              "version": "26.3.27"
            }
          },
          "host": [
            "www.disney.com"
          ],
          "path": "/xhttp",
          "mode": "auto",
          "headers": {
            "X-Custom-Down": "sing-box"
          },
          "user_agent": "chrome",
          "x_padding_bytes": "100-1000",
          "x_padding_obfs_mode": false,
          "x_padding_key": "pad",
          "x_padding_header": "X-Pad",
          "x_padding_placement": "header",
          "x_padding_method": "random",
          "uplink_http_method": "POST",
          "session_placement": "path",
          "session_key": "x_session",
          "session_id_table": "0123456789abcdef",
          "session_id_length": "16",
          "seq_placement": "path",
          "seq_key": "seq",
          "uplink_data_placement": "body",
          "uplink_data_key": "data",
          "uplink_chunk_size": "65536",
          "no_grpc_header": false,
          "no_sse_header": false,
          "sc_max_each_post_bytes": "1000000",
          "sc_min_posts_interval_ms": "10-50",
          "sc_max_buffered_posts": 30,
          "sc_stream_up_server_secs": "1800-3600",
          "server_max_header_bytes": 2097152,
          "quic_congestion": "bbr",
          "quic_up": 65536,
          "xmux": {
            "max_concurrency": "8",
            "max_connections": "2",
            "c_max_reuse_times": "32",
            "h_max_request_times": "600-900",
            "h_max_reusable_secs": "1800-3000",
            "h_keep_alive_period": 45
          }
        }
      }
    }
  ]
}
```

#### 3. Provider 覆写配置

```json
{
  "providers": [
    {
      "tag": "provider1",
      "type": "remote",
      "url": "https://example.com/sub",
      "path": "./provider1.json",
      "override_tls": {
        "reality": {
          "key_share": "hybrid",
          "version": "26.3.27"
        }
      },
      "override_transport": {
        "xhttp_download_enabled": true,
        "xhttp_download_detour": "YOUR_DETOUR"
      }
    }
  ]
}
```