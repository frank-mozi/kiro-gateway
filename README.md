# Kiro Gateway

Kiro Gateway 把 Kiro 企业账号接入本机网关，供 Claude Code CLI 和 Codex CLI 使用。它通过 Kiro 官方组织登录流程认证，默认只监听 `127.0.0.1:20180`，无需 sudo 或 systemd。本项目不是 Kiro 官方产品。

## 快速开始

1. 从 [GitHub Releases](https://github.com/frank-mozi/kiro-gateway/releases) 下载适合平台的 **`kiro-gateway_portable-…`** 完整包：Windows 用 ZIP，Linux 和 macOS 用 TAR.GZ（Apple 芯片选 `darwin_arm64`）。`kiro-gateway_update_…` 是在线更新使用的升级包，不需要手动下载。
2. 将整个包解压到固定的、仅当前用户可写的目录。Windows 双击 `kiro-gateway.exe`；Linux/macOS 在解压目录运行 `./kiro-gateway`。如果浏览器没有打开，手动访问 <http://127.0.0.1:20180/>。
3. 在控制台点“认证”。在 Kiro 页面选 **Your Organization**，填写工作邮箱并完成组织身份认证。
4. 启用模型 API，在“Claude 设置”或“Codex 设置”中选择模型并保存。Claude Code 可用 `/effort` 指定推理强度；未显式指定时沿用 Kiro 默认值。实际可调用的模型取决于账号权限。

**登录状态保存在安装目录的 `data` 中。** 从同一目录重启通常不需要重新登录；另解压到新目录不会自动继承账号。不要公开或分发已运行过的目录，其中可能有数据库、密钥、日志和备份。

**Kiro 企业认证不需要 Google 或 iFlow 凭据。** Gemini CLI、Antigravity 和 iFlow 的独立 OAuth 登录入口默认关闭。如需使用某个入口，请在网关进程的环境中配置自己的 OAuth 应用：分别以 `KIRO_GATEWAY_GEMINI_CLI`、`KIRO_GATEWAY_ANTIGRAVITY` 或 `KIRO_GATEWAY_IFLOW` 为前缀，同时设置 `_CLIENT_ID` 和 `_CLIENT_SECRET`，然后重启。不要把值写进源码或分发包。

## 命令行参数

不带参数运行等同于 `portable`（绿色版模式）。常用命令：

```text
kiro-gateway                        # 绿色版模式，自动打开控制台
kiro-gateway portable --port 20311  # 指定回环端口（1024-65535）
kiro-gateway portable --no-browser  # 不自动打开浏览器
kiro-gateway version                # 输出版本号
kiro-gateway help                   # 查看全部命令
```

`start`、`tray`、`bootstrap` 等命令沿用上游 KeiRouter 的普通部署模式，使用配置文件和密码登录，不属于绿色版的使用流程。

## 安装目录结构

绿色版启动器在安装根目录下创建以下目录：

| 路径 | 内容 |
|---|---|
| `data/` | SQLite 数据库、`master.key`、Kiro 登录凭据和网关访问令牌 |
| `releases/` | 在线更新下载并解压的各版本程序 |
| `downloads/` | 更新过程中的临时文件 |
| `backups/` | 每次升级前的 `data/` 备份，升级失败时用于回滚 |
| `logs/gateway.log` | 网关进程日志，启动失败时优先查看 |
| `current.json` | 当前启用版本的指针，由启动器维护，不要手动编辑 |

启动器强制网关只监听 `127.0.0.1` 并使用 SQLite。`data/`、`backups/`、`logs/` 均包含敏感信息。

## 本地 API

基础地址为 `http://127.0.0.1:20180`。模型接口需要网关访问令牌，可通过 `Authorization: Bearer <令牌>` 或 `x-api-key: <令牌>` 传递。令牌在“Claude 设置”或“Codex 设置”保存时自动生成，也可以在控制台的令牌管理页创建。它只用于访问本地网关，不是 Kiro 凭据。

| 接口 | 用途 |
|---|---|
| `POST /v1/messages` | Anthropic Messages（Claude Code 使用） |
| `POST /v1/responses` | OpenAI Responses（Codex 使用） |
| `POST /v1/chat/completions` | OpenAI Chat Completions，供其他兼容客户端使用 |
| `GET /v1/models` | 模型列表 |
| `GET /healthz` | 健康检查，无需令牌 |

模型 ID 使用 `kiro/<模型名>` 形式，例如 `kiro/claude-opus-5.5`。每个模型在列表中只有一项。请求带工具时，网关默认在提示词中加入分块写入协议（单次写入或编辑不超过 350 行，即原 `-agentic` 行为）；推理强度用 effort 控制。旧的 `-thinking`、`-agentic`、`-thinking-agentic` 后缀仍可调用，只是不再出现在列表中。控制台点“停止”后，模型接口返回 `503`，管理页面和已开始的请求不受影响。

```bash
curl http://127.0.0.1:20180/v1/chat/completions \
  -H "Authorization: Bearer <网关令牌>" \
  -H "Content-Type: application/json" \
  -d '{"model":"kiro/claude-opus-5.5","messages":[{"role":"user","content":"hello"}]}'
```

## 客户端使用与操作注意事项

### 1. 网关目录与登录持久化（避免重复登录与 401）

- **固定运行目录**：Kiro 企业登录凭据（支持自动续期）、加密主密钥（`master.key`）以及分配给本地客户端的访问密钥都保存在安装目录的 `data/` 下。日常关闭重开请始终运行**同一目录**下的程序，无需重新登录 Kiro。
- **切勿混用多个解压目录**：如果另解压到新目录启动，新目录会初始化全新的独立数据库——既不会继承旧目录的 Kiro 登录，也会使客户端配置里保存的旧网关密钥失效并报 `HTTP 401 Unauthorized: invalid API key`（若确实迁移了新目录，需重新点击一次客户端保存配置并彻底重启客户端）。
- **严禁外发运行目录**：切勿将运行过的目录（含 `data/`、`backups/`、`logs/`）上传、共享或打包分发。

### 2. Claude Code 操作注意事项

- **自动配置与模型菜单**：在控制台「**4.1 Claude 设置**」选择模型并保存后，会自动更新 `~/.claude/settings.json`（或 `CLAUDE_CONFIG_DIR`），无需填写 Anthropic 官方 API Key；首次修改前自动备份至 `settings.json.keirouter.bak`。所选模型会设为默认（`ANTHROPIC_MODEL`），并自动去重追加到 `modelPicker.options`（保留您原有的其他自定义项与权限配置）。
- **版本与会话生效**：在 Claude Code 内通过 `/model` 菜单切换自定义模型需 **Claude Code ≥ 2.1.242**。修改并保存网关配置后，请退出并重开已有的 `claude` 终端会话。
- **推理强度（`/effort`）**：可在对话中使用 `/effort` 指定档位（如 `low`、`medium`、`high`、`xhigh`、`max`，以所选 Kiro 模型实际支持为准）；未显式指定时网关不会强加默认值，直接沿用 Kiro 上游模型默认设置。

### 3. Codex CLI 与 Codex Desktop 操作注意事项

- **代理接管与备份**：在控制台「**4.2 Codex 设置**」确认保存后，网关会将 `~/.codex/config.toml`（或 `CODEX_HOME`）中的自定义代理统一替换为 Kiro Gateway，原引用其他自定义代理的 `profile` 会自动继承新代理；您的 ChatGPT 登录文件（`auth.json`）与其他无关配置保持不变，替换前完整备份至 `config.toml.before-kiro-takeover.bak`。
- **动态累加模型目录（`kiro-gateway-models.json`）**：每次在「**4.2 Codex 设置**」选择 Kiro 模型并保存时，网关会自动将该模型的展示名称及支持的推理档位**去重追加**到 `~/.codex/kiro-gateway-models.json`，并在 `config.toml` 中关联 `model_catalog_json`。若希望在 Codex 模型菜单中同时保留多个 Kiro 模型，只需在「4.2 Codex 设置」依次选中各个模型并保存即可。
- **配置变更后必须彻底退出后台进程（关键）**：
  - **Codex Desktop（Windows / macOS）**：在 Windows 上点击窗口右上角 `×` **仅会最小化到右下角系统托盘，不会退出进程**。未退出的旧进程（`ChatGPT.exe` 及其子进程 `codex.exe`）不仅会继续使用内存里的旧密钥和旧模型列表，还可能把旧的 `model_reasoning_effort` 重新覆写回 `config.toml`。每次在网关更新密钥或新增模型后，请务必在**系统托盘图标右键彻底退出**（或结束 `ChatGPT.exe` / `codex.exe` 进程）后再重新打开，并点击 **New thread（新建对话）** 以加载新模型的推理档位。
  - **Codex CLI**：请退出旧终端中的 `codex` 进程后重新运行；若本机驻留了旧的后台守护进程（`~/.codex/packages/app-server-daemon/.../codex.exe`）导致仍报 `401`，结束该残留进程后再启动即可。
- **推理档位（Reasoning Effort）与报错排查**：
  - Codex Desktop 在选中模型后可直接从输入框下方菜单切换档位；Codex CLI 可通过 `-m "kiro/claude-opus-5.5" -c model_reasoning_effort=high` 指定单次会话档位。
  - 档位以当前账号的 Kiro 目录为准。若日志是 `does not support requested effort`，请改选该行列出的档位；`none` 是一个显式值，并不等于省略参数。
  - 在 v0.4.16，`Kiro catalog does not declare native effort support` 表示网关无法从目录确认档位，即使模型可以对话也会拒绝携带 effort 的请求。`0.4.17-dev.1` 兼容版对 Codex 的 `/v1/responses` 请求改为省略 effort，仍向同一账号、同一模型发送请求。请求日志会显示 `Codex effort omitted`，并区分目录中未列出模型或模型没有可用档位声明。已有明确声明时仍严格校验；目录查询失败或 Kiro 拒绝生成时不会当作成功。
- **联网搜索说明**：网关采用纯 HTTPS 直连 Kiro，不依赖 Kiro IDE 或 Kiro CLI。客户端默认携带可选 `WebSearch` / `web_search` 工具声明不会影响正常对话与本地工具调用；显式强制要求执行托管联网搜索的请求会返回 HTTP 400。

## 常见问题

| 现象 | 处理方式 |
|---|---|
| 浏览器没有自动打开 | 手动访问 <http://127.0.0.1:20180/>；端口被占用时用 `portable --port <端口>` 换一个 |
| 启动后窗口立即退出 | 查看安装目录下的 `logs/gateway.log` |
| 客户端报 `401 invalid API key` | 网关目录变了或令牌被撤销。在“Claude 设置”或“Codex 设置”重新保存，并彻底重启客户端 |
| 客户端报 `503` | 模型 API 处于暂停状态，在控制台点“启动” |
| 账号显示“待重连” | Kiro 凭据过期或被企业策略撤销，重新点“认证” |
| `This version of Kiro is no longer supported` | 升级到 0.4.13 或更高版本 |
| 模型列表为空或缺少某个模型 | 在模型设置里点“刷新模型”；实际可用模型取决于账号权限 |

## 在线更新

支持在线更新的启动器从本仓库的最新正式 Release 读取签名清单。用户确认后，网关只下载当前平台的升级包，验证 Ed25519 签名和 SHA-256，再备份数据并重启。更新源和发布者公钥可以在“检查更新 → 高级选项”配置。旧启动器的一次性迁移见[绿色版使用说明](./deploy/PORTABLE.md)。

发布者应使用 `vX.Y.Z` 标签，并把 `manifest.json` 和其中列出的各平台升级 ZIP **分别**作为 Release 附件上传；`kiro-gateway_portable-…` 完整包另行上传。签名私钥不进入代码库、完整包或 Release。

## 从源码构建

需要 Go 1.26+ 和 Node.js 24。在仓库根目录执行：

```powershell
npm.cmd --prefix frontend ci
npm.cmd --prefix frontend run build
go build -trimpath -o kiro-gateway.exe ./backend/cmd/keirouter
.\kiro-gateway.exe portable --no-browser
```

启动时需要可执行文件旁的 `frontend/dist`。开发构建用于本地验证，不能代替带正式版本号和签名的发布包。

常用检查：

```powershell
go test ./backend/...
npm.cmd --prefix frontend run typecheck
```

### 打包发布

`scripts/build-portable.py` 在 Windows 上一次构建 Windows x64、Linux x64 / arm64 和 macOS x64 / arm64 五个绿色包，并生成签名更新源。需要 Python 3.11+、Go 和 Node.js：

```powershell
python scripts/build-portable.py 0.4.24 --notices <依赖许可证目录> --key <离线签名私钥> --notes "发布说明"
```

输出在 `dist/portable-<版本>/`：

- `kiro-gateway_portable-<版本>_<系统>_<架构>.zip` 或 `.tar.gz`：完整绿色包，解压即用，也用于手动替换。
- `update-feed/`：`manifest.json`、各平台升级包 `kiro-gateway_update_<版本>_<系统>_<架构>.zip`、`checksums.txt` 和 `publisher-public-key.txt`。
- `SHA256SUMS.txt`：完整包和升级包的校验和，随 Release 上传。
- `kiro-gateway_update-feed-<版本>.zip`：更新源归档，仅本地留存。

脚本会验证清单签名并逐个核对 SHA-256，目标目录已存在时拒绝覆盖。不传 `--key` 会生成临时密钥，只适合本地测试：其公钥与已发布版本不同，已安装的网关会拒绝这次更新。正式私钥用 `kiro-gateway release keygen --out <路径>` 生成，保存在代码库和构建目录之外。

### 代码结构

后端 Go 模块路径仍为 `github.com/mydisha/keirouter/backend`，便于合并上游更新。与 Kiro Gateway 相关的主要代码：

| 路径 | 内容 |
|---|---|
| `backend/cmd/keirouter/` | 入口和命令行，`portable.go` 为绿色版与发布命令 |
| `backend/internal/portable/` | 绿色版启动器：进程管理、在线更新、签名校验、备份与回滚 |
| `backend/internal/oauth/kiro_enterprise.go` | Kiro 企业组织登录 |
| `backend/internal/connectors/kiro*.go` | Kiro 上游连接器、模型目录和推理档位处理 |
| `backend/internal/clitools/` | Claude Code、Codex 等客户端配置的读写 |
| `backend/internal/gateway/` | HTTP 路由、鉴权和管理接口，`gateway_control.go` 控制模型 API 启停 |
| `frontend/src/pages/Manager.tsx` | 中文控制台主页面 |
| `frontend/src/pages/KiroEnterpriseAuth.tsx`、`PortableUpdates.tsx` | 认证和在线更新面板 |
| `scripts/build-portable.py` | 发布打包脚本 |

## 许可证

本项目基于 [KeiRouter](https://github.com/mydisha/keirouter) 开发，保留上游版权声明，采用 [MIT 许可证](./LICENSE)。随包第三方依赖按各自许可证分发。
