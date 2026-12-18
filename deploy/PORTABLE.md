# Kiro Gateway

从 Release 下载 `kiro-gateway_portable-<版本>_<系统>_<架构>` 完整包（Windows 为 `.zip`，Linux / macOS 为 `.tar.gz`；Apple 芯片选 `darwin_arm64`），解压到当前用户可写的本地目录。不要只拷贝可执行文件。`kiro-gateway_update_<版本>_<系统>_<架构>.zip` 是在线更新使用的升级包，由网关自动下载，不需要手动获取。0.4.23 及更早版本的 Release 中，升级包名为 `kiro-gateway_<版本>_<系统>_<架构>.zip`。

- Windows：双击 `kiro-gateway\kiro-gateway.exe`。
- Linux / macOS：进入 `kiro-gateway` 目录，运行 `./kiro-gateway`。如缺少执行权限，先运行 `chmod u+x ./kiro-gateway`。
- macOS 提示“无法验证开发者”或“已损坏”时，在解压目录的上一级运行 `xattr -dr com.apple.quarantine kiro-gateway`，再启动。
- 浏览器未自动打开时，访问 `http://127.0.0.1:20180/`。如需指定端口，使用 `portable --port 20311` 启动参数。

在控制台依次进行企业认证、启动和客户端配置。企业认证使用官方组织登录；不要把含有本地账号、密钥、日志或备份的运行目录分发给其他人。

在“4.2 Codex 设置”确认保存后，Kiro Gateway 成为默认且唯一的自定义模型代理，并将新选中的 Kiro 模型（含推理档位配置）去重补充到 `kiro-gateway-models.json`。引用被移除代理的 profile 会继承新的代理和默认模型；其他设置和登录文件不变。替换前的完整配置保存在原文件旁的 `config.toml.before-kiro-takeover.bak`，请私下保管。完全退出并重新打开 Codex Desktop 以加载配置与模型目录。

从 0.4.13 起，网关发送生成请求时使用自己的客户端标识 `kiro-gateway`。如果旧版本能列出模型，但请求详情提示 “This version of Kiro is no longer supported”，请升级网关并发送一条简短消息验证生成；无需为此更改模型别名或重新登录。

**Codex effort 兼容（0.4.17-dev.1）**：若 Kiro 目录读取成功但没有目标模型的可用档位声明，网关在请求日志标注 `Codex effort omitted`，不发送 effort，由 Kiro 自行决定。模型明确声明了其他档位时，选择不支持的值仍会报错。此行为仅用于识别为 Codex 的 Responses 请求，不代表账号获得了新的模型权限。

**在线更新**：打开“检查更新”，网关默认检查 `https://github.com/frank-mozi/kiro-gateway` 的最新正式 Release。确认安装后下载当前平台的升级包，校验签名与 SHA-256 后才会停止旧进程。无需 GitHub 登录或手动下载文件。可以在“高级选项”保存其他公开 GitHub 仓库和通过可信渠道核实的发布者公钥。网络或验证失败不会自动改用其他发布源。

**联网搜索（0.4.14）**：Kiro 模型请求直连 HTTP，不启动或连接 Kiro IDE、CLI 或 ACP。网关目前不能通过此接口验证企业 Web Tools 权限，不执行托管搜索，也不会改用第三方搜索。仅声明可选搜索工具不影响普通对话；API 显式强制托管搜索时返回 HTTP 400，不会把模型自身知识当作搜索结果。客户端自定义的同名函数不是托管搜索。

`0.4.15-dev.1` 是本地协议预览，不是联网搜索发布版。回环 HTTPS 测试使用固定搜索结果验证 Claude Messages 和 Codex Responses 的普通及流式返回。预览不含线上授权或搜索适配器，不会因为本地测试通过而启用企业搜索。

在线更新由启动器负责。0.4.11 及更早的启动器需要一次手动迁移：完全退出网关并备份原安装目录，将新版完整包中 `kiro-gateway` 目录的**内容**放入原安装根目录，保留运行数据和备份。如果存在 `current.json`，退出时先将它备份并移出根目录，让新启动器加载随包提供的界面，而不是之前选中的旧版本。从新启动器启动；不要同时运行两个启动器。此后的在线升级会保留账号和设置。

从 0.4.23 起，升级包的根目录和可执行文件统一命名为 `kiro-gateway`。0.4.22 及更早的启动器无法识别新格式，在线更新会在下载校验阶段失败，不会停止正在运行的网关。请按上一段的方式手动换成新版完整包一次，此后可继续在线更新。

从 0.4.24 起，升级包改名为 `kiro-gateway_update_…`，与完整包 `kiro-gateway_portable-…` 区分。0.4.23 的启动器只识别旧的升级包名，在线更新到 0.4.24 时会在下载前报“unexpected platform asset filename”，正在运行的网关不受影响；请手动换成 0.4.24 完整包一次，此后可继续在线更新。

许可证见 `LICENSE` 和 `dependency-notices`。
