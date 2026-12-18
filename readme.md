# 零一手记 · ZeroOne

零一手记是一套可自行部署的个人博客。读者可以按分类、专栏、标签或时间找到文章；博主可以在后台用 Markdown 写作、管理草稿与发布内容，并自定义首页和关于页。

项目基于 Go、Gin、GORM 和 MySQL。前台与后台都由同一个 Go 服务渲染，Vditor 等主要前端依赖随包提供，无需安装 Node.js 或单独构建前端。

[前台功能](#前台功能) · [后台功能](#后台功能) · [快速部署](#快速部署) · [项目结构](#项目结构) · [常见问题](#常见问题)

## 前台功能

| 页面 | 功能 |
| --- | --- |
| 首页 `/` | 欢迎区、最新文章、置顶文章和博主名片，支持自定义首屏内容。 |
| 文章列表 `/articles` | 浏览已发布文章，按标签筛选。分类和专栏各有独立列表，分类页可以按标题搜索。 |
| 分类与标签 `/topics` | 浏览「分类 → 专栏 → 标签」组织的内容，查看各分类和专栏的文章数量。 |
| 历史归档 `/archive` | 按年月回看已发布文章。 |
| 文章详情 `/post/:slug` | 渲染 Markdown，提供文章目录、代码复制、上一篇和下一篇；旧的数字 ID 链接会跳转到对应的文章地址。 |
| 关于 `/about` | 展示博主简介、Markdown 正文、联系方式和社交链接。 |

## 后台功能

从 `/admin/login` 登录管理后台。

- **写作与发布**：Vditor 支持所见即所得、即时渲染和 Markdown 源码模式。可上传正文图片和封面，保存草稿、发布、撤回、置顶和批量移动文章。删除的文章可在回收站恢复。
- **分类与专栏**：管理顶级分类、专栏和文章标签，可隐藏前台的专栏入口。隐藏后，已发布文章和原有链接仍可访问。
- **站点设置**：修改站点标题、图标、Markdown 公告、页脚、首页欢迎区、博主资料和关于页。仪表盘和关于页使用相同的全站文章阅读量口径。
- **账号与邮件**：支持图形验证码、登录限流、登录记录和注销全部会话。配置 SMTP 并验证绑定登录邮箱后，可以通过邮件找回密码。
- **备份与运行环境**：在后台创建、下载和删除 MySQL 备份，测试并保存数据库连接，或生成供管理员手动安装的 Nginx 反向代理配置。

## 快速部署

两种方式都需要一个可访问的 MySQL 实例。已有对应平台的发布包时，服务器无需安装 Go；从源码构建需要 Go **1.26.11 或更高版本**。启动脚本需要 Bash 和 `nohup`。Redis、SMTP、Nginx 和 systemd 都不是首次启动的必需项。

### 1. 创建数据库

先用 MySQL 管理账号执行以下 SQL。示例假定博客与 MySQL 部署在同一台机器，执行前请替换密码。如果数据库在另一台机器上，请将账号的主机部分改为应用服务器的实际来源地址。

```sql
CREATE DATABASE IF NOT EXISTS gin_blog
  CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER 'blog_user'@'localhost' IDENTIFIED BY 'REPLACE_WITH_A_STRONG_PASSWORD';
GRANT ALL PRIVILEGES ON gin_blog.* TO 'blog_user'@'localhost';
```

应用启动时会在这个数据库内创建或迁移表，因此应用账号需要对这个库有建表和修改表结构的权限。

### 2. 准备程序并配置 MySQL

**使用发布包：** 将与你的服务器平台匹配的 `.tar.gz` 解压，进入解压出来的目录。包内已有 `bin/zeroone`、模板、静态资源、启动脚本和 `config/config.yaml`。

**从源码部署：** 在源码根目录执行 `./build.sh`。选择 `1` 构建本机平台的版本，或选择 `2` 构建 Linux amd64 版本，再输入版本号。发布目录和 `.tar.gz` 压缩包都在 `output/`。进入发布目录继续配置；部署到另一台机器时，将压缩包复制到目标机器再解压。

在**发布目录**中编辑 `config/config.yaml` 的 `mysql` 段：

```yaml
mysql:
  host: 127.0.0.1
  port: 3306
  user: blog_user
  password: "REPLACE_WITH_A_STRONG_PASSWORD"
  dbname: gin_blog
```

将密码换成上一步实际设置的值。首次部署建议保留 `app.base_path` 为空，并将博客部署在域名根路径。

### 3. 启动并登录

```bash
./start.sh
./start.sh status
```

默认端口是 `8081`。在服务器本机可访问：

- 博客首页：`http://127.0.0.1:8081/`
- 管理后台：`http://127.0.0.1:8081/admin/login`

全新部署时，`start.sh` 会生成随机初始密码并保存到发布目录下的 `.service.env`。用用户名 `admin` 和该文件中的 `ADMIN_INIT_PASSWORD` 登录，再到「账号安全」修改密码。首次登录后，可以在「系统设置 → 全局设置」修改站点名称和首页展示，再新建并发布一篇文章验证前台。

### 日常运行与公网访问

| 操作 | 命令或位置 |
| --- | --- |
| 查看运行状态 | `./start.sh status` |
| 查看应用日志 | `./start.sh logs`，或 `tail -f logs/app.log` |
| 检查部署目录权限 | 用运行账号执行 `./start.sh check-permissions` |
| 重启或停止 | `./start.sh restart` / `./start.sh stop` |
| 交互设置端口（nohup 模式） | `./start.sh configure`，保存后会重启 |
| 改为开机自启 | 执行 `./start.sh systemd` 查看说明。安装前按实际情况修改 `config/zeroone.service` 的用户和路径；交给 systemd 后用 `systemctl` 启停。 |

公开部署时，建议用 Nginx 将域名根路径转发到应用端口，配置 HTTPS，并用防火墙限制应用端口直接暴露到公网。后台「系统设置 → 运行环境」可以生成 Nginx 配置；证书、启用配置和重载 Nginx 由服务器管理员处理。如果反向代理不在本机，按实际代理地址设置 `TRUSTED_PROXIES`（逗号分隔）。

### 日志文件

| 文件 | 用途 |
| --- | --- |
| `logs/app.log` | 启停、应用运行消息、错误（`[ERROR]`）和 Gin 框架诊断。排查启动失败先看这里。 |
| `logs/access.log` | HTTP 请求的路径、状态码和耗时，用于排查访问与性能问题。 |
| `logs/operation.log` | 后台操作、鉴权与登录、备份等审计信息。 |

同一请求可能同时有访问摘要、错误详情或操作审计，它们用于不同的排查场景。systemd 托管时仍可用 `journalctl -u zeroone.service` 查看控制台输出。旧 `startup.log` 和 `error.log` 会原样保留，升级重启后不再写入，可按需归档。

Linux 可将 `config/zeroone.logrotate.example` 复制到 `/etc/logrotate.d/zeroone`。按实际部署目录及 systemd 的 `User=` / `Group=` 调整后，用 `sudo logrotate -d /etc/logrotate.d/zeroone` 检查。示例每天检查轮转（也会在检查时处理超过 50 MB 的日志），保留最近 14 份。应用持续持有日志文件句柄，示例用 `copytruncate` 避免重启；拷贝与截断之间新写入的少量记录可能丢失。

新版部署包解压为 `zeroone_v<版本号>/`。先确认部署目录和运行账号：`systemctl show zeroone.service -p User -p Group -p WorkingDirectory -p ExecStart`。

**解压后先交接权限，预检通过再停旧服务。** 以下以运行账号 `zeroone`、使用该账号主组为例。将 `dir` 改成这次刚解压的新版目录；不要对旧目录或 `/opt` 执行递归改权。如果 unit 显式设置了其他组，按实际设置调整。

```bash
dir=/opt/zeroone_v1.2.9
sudo chown -R zeroone: "$dir" &&
  sudo chmod u+rwx "$dir" &&
  sudo -u zeroone /bin/bash "$dir/start.sh" check-permissions
```

预检通过后，备份 MySQL 并停止旧实例。用运行账号执行以下命令，将最后的参数换成 **当前实际使用的旧目录**：

```bash
sudo -u zeroone /bin/bash "$dir/upgrade.sh" /opt/zeroone
```

脚本备份并迁移现有的 `config/config.yaml`、`.runtime.json`、`.service.env`、`.app_keys`、旧版 `.jwt_secret`、`upload/` 和 `backups/`，同时备份新版中将被替换的文件。备份保存在新目录内的 `.zeroone-upgrade-backup.*`，其中可能包含凭据。脚本不修改旧目录、MySQL、Nginx 或 systemd 配置。

迁移前后脚本会检查当前账号能否写入运行目录和已有日志、读取配置和密钥。以 root 执行的检查不能代替服务账号的检查。迁移和预检均通过后，将 systemd 的 `WorkingDirectory` 和 `ExecStart` 一起切换到新版实际路径，或用固定部署路径指向新版目录。修改 unit 后执行 `sudo systemctl daemon-reload`。如果先前多次启动失败，执行 `sudo systemctl reset-failed zeroone.service` 清除启动限制，再执行 `sudo systemctl start zeroone.service`。验证首页、后台和旧图片。启动可能迁移表结构，回滚时也要考虑恢复升级前的数据库备份。构建版本可在后台右上角「管理员 → 关于」查看。

邮件授权码的密文在 MySQL，解密密钥在 `.app_keys`。须同时保留数据库和写入该授权码时使用的密钥，不要先启动尚未迁移密钥的新版目录。旧部署若由 systemd 环境提供 `MAIL_CONFIG_KEY` 或 `JWT_SECRET`，也要保留原环境配置。

## 项目结构

```text
.
├── main.go            # 应用入口、路由与启动迁移
├── router/            # 前台页面、后台页面及 API 路由
├── controller/       # 前台和后台请求处理
├── service/          # 文章、账号、邮件与运行环境等业务逻辑
├── model/            # 数据模型
├── db/               # MySQL 连接
├── middware/         # 登录鉴权、请求日志和操作审计
├── pkg/              # 配置、日志等公共组件
├── templates/        # 前台模板（default）和后台模板（admin）
├── static/           # CSS、JavaScript、图片和第三方前端库
├── config/           # 配置示例和 systemd 服务模板
├── build.sh          # 编译和打包
└── start.sh          # 启动和进程管理
```

本地开发时也可以跳过打包。先按上面的步骤准备 MySQL，然后在源码根目录执行：

```bash
cp -n config/config.example.yaml config/config.yaml
# 先编辑 config/config.yaml，填入实际的 MySQL 连接信息
ADMIN_INIT_PASSWORD="$(openssl rand -hex 18)" bash -c '
  printf "本地初始密码：%s\n" "$ADMIN_INIT_PASSWORD"
  exec go run .
'
```

此命令仅供本地开发使用。密码只在终端显示，不写入 `.service.env`；已经初始化过的正常账号不会随重启更换密码。运行全量测试前，请将 `config/config.yaml` 指向专用的测试 MySQL 数据库，再执行 `go test ./...`。

## 常见问题

### 如何调整首页置顶顺序？

在「内容创作 → 文章列表」打开已发布文章的置顶开关，再点工具栏的「管理首页置顶」。这里显示所有已发布的置顶文章，不受列表筛选或分页影响。点击「上移」或「下移」后立即保存，刷新首页即可看到变化。新置顶会排到末尾；撤回发布会取消置顶。升级会保留原有首页顺序，调整也不会改动文章权重。

### 启动失败，或者数据库配置改了没生效？

先查看 `logs/app.log`。如果由 systemd 托管，也可执行 `journalctl -u zeroone.service -n 80 --no-pager`。确认 MySQL 能从应用机器访问、目标数据库已创建、账号有迁移权限。数据库配置优先级为 **`.runtime.json` 中后台保存的配置 > `MYSQL_*` 环境变量 > `config/config.yaml`**。在后台保存新连接后需要重启；修改 YAML 时，也要检查是否有更高优先级的配置覆盖。

### 首页能打开，但看不到新文章？

先确认文章已发布，再清除当前页面的分类或标签筛选。草稿、撤回的文章和回收站里的文章不会作为已发布内容展示。

### 初始密码在哪？忘记修改后的密码怎么办？

全新部署通过 `./start.sh` 启动时，初始密码在 `.service.env`。`ADMIN_INIT_PASSWORD` 只在管理员表为空时生效；已有账号的密码不会在启动时被重置。若从仍在使用历史默认口令的旧站升级，请先登录旧站修改密码。若已经配置 SMTP 并验证绑定登录邮箱，可访问 `/admin/recover` 找回；公开展示的联系邮箱与管理员登录邮箱是两个独立设置。

### 升级后为什么邮件授权码输入框是空的？

授权码不回显。「已保存，留空沿用」表示仍可使用；勾选「启用邮件发送」后，可留空保存并发测试邮件。「无法解密」表示密文仍在，先备份当前 `.app_keys`，再停服务并从与当前 MySQL 数据备份配套的旧部署目录或升级备份恢复原 `.app_keys`（属主应为服务账号，权限 `0600`），然后启动测试。恢复整份密钥可能要求重新登录。如果密钥确实找不到且启动因缺少密钥被拦截，可临时在服务环境设 `ZEROONE_ALLOW_MAIL_KEY_RESET=1` 启动，随后在后台填入新的授权码并移除临时环境变量。

### 为什么后台无法创建备份？备份包含图片吗？

在应用服务器安装包含 `mysqldump` 的 MySQL 客户端，并确认运行服务的用户可以执行它、写入 `backups/`。后台生成的 `.sql` 只备份数据库，图片和其他上传文件要单独备份 `upload/`，配置和密钥也应单独保存。

### 为什么提示二进制无法执行，或者页面缺样式？

用 `uname -m` 检查服务器架构，确认发布包与系统及 CPU 架构匹配（例如 Linux amd64 对应 `x86_64`）。请解压完整发布包并从发布根目录启动，保留 `templates/` 和 `static/`。如果仅反向代理访问时缺样式，检查是否完整转发站点根路径及 `/static/`、`/upload/`。

### 头像上传成功，为什么前台和后台都不显示？

从页面取得头像的 `/upload/images/...` 地址，在服务器上分别请求应用端口（默认 `127.0.0.1:8081`）和公网域名。若应用返回 `200`、公网返回 `403`，检查 HTTPS 站点里是否有旧的 `/upload/` 图片规则（例如 `root` 或 `alias`）。将该路径交给 Go 服务处理，通常可移除单独的规则，让它走现有的 `location /` 反向代理。执行 `sudo nginx -t` 通过后再重载 Nginx。这样 Nginx 无需直接读取上传目录。如果应用也返回 `404`，检查当前服务目录里的 `upload/images/` 是否包含该文件，尤其是升级后是否已迁移上传目录。

## 许可证与反馈

项目采用 [MIT 许可证](LICENSE)。欢迎在仓库提交 Issue 或 Pull Request。报告缺陷时，请附上版本、运行环境、复现步骤和脱敏日志；安全漏洞请按 [安全政策](SECURITY.md) 私下报告。

公开源码前，请检查待提交文件和 Git 历史，避免包含真实 `config/config.yaml`、`.service.env`、`.runtime.json`、`.app_keys`、数据库备份或上传内容。仓库提供的配置起点是 [`config/config.example.yaml`](config/config.example.yaml)。
