# Registry API 设计

## 概述

Registry API 是 prompts-glue 的远程 server 接口，面向 `glue` CLI、用户端门户和管理界面提供提示词包注册、搜索、查看、下载、发布、版本管理、依赖解析和实时生成能力。

Registry 负责维护已发布提示词包及其版本、package 属性、内容、表达式、依赖关系、发布审计和访问控制。CLI 在非本地模式下通过 Registry API 完成远程包操作。

## 设计目标

- 为提示词包提供统一的远程发布、发现、下载和升级入口。
- 支持普通提示词和复合提示词的版本化管理。
- 支持根据 expression 解析依赖并生成复合提示词结果。
- 支持实时提示词生成，配合缓存减少重复 token 消耗。
- 支持 CLI、Web、Manager 使用同一套 API 语义。
- 返回结构稳定，便于命令行展示、前端渲染和自动化处理。

## API 基础约定

Registry API 遵循 [api.md](api.md) 中定义的通用 API 基础约定，包括数据格式、认证方式、统一响应结构、错误对象、分页结构和安全要求。

| 项目 | 说明 |
|---|---|
| API 前缀 | `/api/registry` |
| 包内容格式 | Markdown 内容体与 package 属性分离传输 |

公开搜索、查看公开包和下载公开包可匿名访问；发布包、废弃版本、查看私有包和缓存管理必须按权限认证。

## 数据对象

### Package 属性

Package 属性与 [prompts.md](prompts.md) 中的“Package 属性”保持一致。

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | 字符串 | 是 | 包名 |
| version | 字符串 | 是 | 版本号 |
| description | 字符串 | 是 | 提示词用途说明 |
| status | 版本状态 | 是 | 取值见 dicts.md |
| category | 提示词分类 | 是 | 取值见 dicts.md |
| tags | 字符串列表 | 否 | 标签 |
| author | 字符串 | 否 | 作者或维护者 |
| repository | 字符串 | 否 | 源码仓库或维护仓库地址 |
| homepage | 字符串 | 否 | 介绍页面、文档页面或项目主页地址 |
| license | 字符串 | 否 | 授权协议 |
| type | 提示词类型 | 是 | 取值见 dicts.md |
| visibility | 资源可见性 | 否 | 取值见 dicts.md；发布时设置，未提供默认公开 |
| expression | 字符串 | 条件必填 | 复合提示词计算表达式 |
| dependencies | 依赖列表 | 否 | 系统根据 expression 自动计算动态生成 |
| created_at | UTC 时间 | 是 | 创建时间 |

### Package 内容

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| package | Package 属性 | 是 | 提示词包元数据 |
| content | 字符串 | 是 | Markdown 内容体 |
| readme | 字符串 | 否 | 包说明内容 |
| checksum | 字符串 | 否 | 内容校验摘要 |

### 依赖对象

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | 字符串 | 是 | 依赖包名 |
| version_rule | 版本选择规则 | 否 | expression 中声明的版本规则 |
| resolved_version | 字符串 | 是 | 实际解析到的版本 |
| optional | 布尔值 | 否 | 是否允许缺失 |
| affects_compute | 布尔值 | 否 | 依赖变化是否影响重新计算 |

### 计算记录

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| expression | 字符串 | 是 | 本次计算使用的表达式 |
| dependencies | 依赖列表 | 是 | 实际解析到的依赖 |
| cache_hit | 布尔值 | 是 | 是否命中缓存 |
| cache_key | 字符串 | 否 | 缓存键摘要 |
| token_usage | Token 用量摘要 | 否 | 输入、输出和总 token |
| computed_at | UTC 时间 | 是 | 计算完成时间 |

## 接口清单

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/auth/methods` | 查询 Web 门户启用的认证方式与 OIDC 入口信息 |
| POST | `/auth/login` | 登录并获取访问凭据 |
| GET | `/auth/oidc/login` | 发起 Web 域 OIDC 授权码登录并重定向至 IdP |
| GET | `/auth/oidc/callback` | 接收 IdP 回调，校验身份并签发一次性交换码回跳前端 |
| POST | `/auth/oidc/exchange` | 使用一次性交换码换取 WEB 域访问令牌与用户信息 |
| GET | `/auth/me` | 查看当前登录身份 |
| GET | `/tokens` | 列出当前用户的访问令牌（登录令牌与 PAT） |
| POST | `/tokens` | 创建个人访问令牌（明文仅返回一次） |
| DELETE | `/tokens/{id}` | 吊销指定访问令牌 |
| GET | `/packages` | 搜索提示词包 |
| GET | `/packages/{name}` | 查看包概要和版本列表 |
| GET | `/packages/{name}/versions/{version}` | 查看指定版本详情 |
| GET | `/packages/{name}/versions/{version}/content` | 下载指定版本内容 |
| POST | `/packages` | 发布新提示词包版本 |
| POST | `/packages/{name}/versions/{version}/deprecate` | 废弃指定版本 |
| POST | `/packages/{name}/star` | 收藏包（鉴权） |
| DELETE | `/packages/{name}/star` | 取消收藏（鉴权） |
| GET | `/my-stars` | 查看当前用户收藏的包（鉴权） |
| POST | `/resolve` | 解析包名和版本规则 |
| POST | `/dependencies/resolve` | 解析 expression 依赖图 |
| POST | `/generate` | 根据 expression 实时生成提示词 |
| POST | `/template` | 渲染整段模板，逐 `{{...}}` 占位符生成并组装（纯文本进 / 纯文本出） |
| GET | `/cache` | 查看服务端计算缓存信息 |
| DELETE | `/cache` | 清理服务端计算缓存 |
| GET | `/health` | 查看 Registry 服务状态 |

## 认证接口

registry 认证接口面向 web 域用户，签发 WEB 域访问令牌。管理端用户登录与身份接口见 [app-manager.md](app-manager.md)，签发 MANAGER 域令牌。

### 登录

| 项目 | 说明 |
|---|---|
| 方法 | POST |
| 路径 | `/api/registry/auth/login` |
| 认证 | 不需要 |
| 用途 | web 域用户登录，获取访问 Registry 的 WEB 域访问凭据 |

请求字段：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| username | 字符串 | 是 | 用户名或邮箱 |
| password | 字符串 | 是 | 密码凭据 |

凭据校验按账号来源与 `web.auth_methods` 配置分派：LOCAL 来源需启用 `local` 并校验本地密码摘要；LDAP 来源需启用 `ldap`（且启用 LDAP 服务）并以其 external_id（DN）+ 密码发起 LDAP bind 校验；OIDC 来源仅经 OIDC 流程登录；WEB 来源（预留）当前不可登录。web 域令牌只能访问 registry 与 web 鉴权路由，访问管理 API 返回 403。

响应数据：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| access_token | 字符串 | 是 | 访问凭据 |
| expires_at | UTC 时间 | 否 | 过期时间 |
| user | 用户对象 | 是 | 当前用户信息（含来源 source） |

### 认证方式查询

| 项目 | 说明 |
|---|---|
| 方法 | GET |
| 路径 | `/api/registry/auth/methods` |
| 认证 | 不需要 |
| 用途 | 返回 Web 门户启用的认证方式列表与 OIDC 登录入口配置 |

响应数据：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| methods | 字符串列表 | 是 | 启用的认证方式（`local`、`ldap`、`oidc`） |
| oidc | 对象 | 是 | 包含 `enabled`（布尔）、`display_name`（展示名）、`login_url`（发起登录路径） |

### OIDC 登录与交换

| 接口 | 方法 | 说明 |
|---|---|---|
| `/api/registry/auth/oidc/login` | GET | 校验已启用 OIDC，支持可选 `redirect`（站内相对路径），生成 state/nonce/PKCE 并重定向至 IdP |
| `/api/registry/auth/oidc/callback` | GET | 校验 state 与 id_token，匹配或自动创建用户，生成短期一次性交换码并重定向至 `/login?oidc_code=...`；失败重定向 `/login?oidc_error=...` |
| `/api/registry/auth/oidc/exchange` | POST | 请求体 `{ "code": "<交换码>" }`，一次性消费并返回与 `/auth/login` 相同的 `{ access_token, user }` |

### 当前身份

| 项目 | 说明 |
|---|---|
| 方法 | GET |
| 路径 | `/api/registry/auth/me` |
| 认证 | 需要 |
| 用途 | 返回当前登录用户、权限和默认命名空间 |

## 包查询接口

### 搜索包

| 项目 | 说明 |
|---|---|
| 方法 | GET |
| 路径 | `/api/registry/packages` |
| 认证 | 公开包可匿名，私有包需要认证 |
| 用途 | 搜索、筛选和分页浏览提示词包 |

查询参数：

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| q | 字符串 | 否 | 按包名、描述、标签搜索 |
| category | 提示词分类 | 否 | 按分类筛选 |
| tag | 字符串 | 否 | 按标签筛选 |
| author | 字符串 | 否 | 按作者筛选 |
| status | 版本状态 | 否 | 按版本状态筛选 |
| type | 提示词类型 | 否 | 按提示词类型筛选 |
| sort | 字符串 | 否 | 排序：`updated`（最新，默认）/ `stars`（收藏）/ `downloads`（下载量）/ `references`（引用） |
| page | 数值 | 否 | 页码 |
| page_size | 数值 | 否 | 每页数量 |

响应数据为分页结构，`items` 中每项包含包名、描述、最新版本、状态、分类、标签、作者、更新时间、下载量、引用量（`reference_count`，被复合提示词引用的版本数）、收藏量（`star_count`）以及当前用户是否已收藏（`starred`）。

### 查看包概要

| 项目 | 说明 |
|---|---|
| 方法 | GET |
| 路径 | `/api/registry/packages/{name}` |
| 认证 | 根据包可见性决定 |
| 用途 | 查看包概要和版本列表 |

响应数据：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | 字符串 | 是 | 包名 |
| description | 字符串 | 是 | 包说明 |
| latest_version | 字符串 | 否 | 最新可用版本 |
| versions | 版本概要列表 | 是 | 版本列表 |
| tags | 字符串列表 | 否 | 标签 |
| category | 提示词分类 | 是 | 分类 |

### 查看版本详情

| 项目 | 说明 |
|---|---|
| 方法 | GET |
| 路径 | `/api/registry/packages/{name}/versions/{version}` |
| 认证 | 根据包可见性决定 |
| 用途 | 查看指定版本 package 属性、依赖和计算记录 |

响应数据包含 Package 属性、依赖列表、计算记录、发布者和发布时间。

### 下载版本内容

| 项目 | 说明 |
|---|---|
| 方法 | GET |
| 路径 | `/api/registry/packages/{name}/versions/{version}/content` |
| 认证 | 根据包可见性决定 |
| 用途 | 下载指定版本提示词内容 |

查询参数：

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| format | 字符串 | 否 | 响应形态，见下表；默认 `json` |
| view | 布尔值 | 否 | `true` 时仅预览，不累计下载统计 |
| include_dependencies | 布尔值 | 否 | 是否同时返回依赖包信息 |

`format` 取值：

| 值 | 响应 | 说明 |
|---|---|---|
| `json` 或未提供 | 统一 API 外壳 + Package 内容对象 | 默认；CLI `add`/`upgrade` 与 Web 预览加载使用 |
| `raw` | 纯文本正文 | `Content-Type: text/markdown; charset=utf-8`，仅返回 Markdown 提示内容体，不含 package 元数据与 API 外壳；Web「提示内容 URL」使用 |

响应数据（`format=json`）为 Package 内容。CLI 的 `add` 和 `upgrade` 命令使用该接口获取包内容。

`format=raw` 时：

- 成功直接写出正文，不使用统一 JSON 外壳。
- 失败仍返回统一错误 JSON，便于客户端识别。
- 可与 `view=true` 组合：预览用 URL 不累计下载；curl 下载包使用默认 `format` 并计次。

## 发布接口

### 发布包版本

| 项目 | 说明 |
|---|---|
| 方法 | POST |
| 路径 | `/api/registry/packages` |
| 认证 | 需要 |
| 用途 | 发布一个新的提示词包版本 |

请求字段：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| package | Package 属性 | 是 | 提示词包属性 |
| content | 字符串 | 是 | Markdown 内容体 |
| compute | 布尔值 | 否 | 是否在发布前计算复合提示词 |
| dry_run | 布尔值 | 否 | 只校验不发布 |

发布校验：

- 包名必须符合包命名规则。
- 版本号必须符合语义化版本规则。
- `type` 为 composite 时必须提供 expression。
- dependencies 由 Registry 根据 expression 解析生成，不信任客户端手工传入结果。
- 相同包名和版本已发布时不得覆盖。
- 发布者必须具备目标包或命名空间的维护权限。

响应数据：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| package | Package 属性 | 是 | 发布后的 package 属性 |
| dependencies | 依赖列表 | 是 | Registry 解析后的依赖 |
| calculation | 计算记录 | 否 | 复合提示词计算记录 |
| warnings | 字符串列表 | 否 | 非阻断性校验提示 |

### 废弃版本

| 项目 | 说明 |
|---|---|
| 方法 | POST |
| 路径 | `/api/registry/packages/{name}/versions/{version}/deprecate` |
| 认证 | 需要维护权限 |
| 用途 | 将指定版本标记为废弃 |

请求字段：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| reason | 字符串 | 是 | 废弃原因 |
| replacement | 字符串 | 否 | 建议替代包或版本 |

废弃不会删除历史版本，也不破坏依赖该精确版本的可复现性。

## 收藏（Star）接口

收藏为包级关系（不区分版本）；同一用户对同一包只能收藏一次，可取消。

### 收藏包

| 项目 | 说明 |
|---|---|
| 方法 | POST |
| 路径 | `/api/registry/packages/{name}/star` |
| 认证 | 需要 |
| 用途 | 收藏指定包，幂等 |

### 取消收藏

| 项目 | 说明 |
|---|---|
| 方法 | DELETE |
| 路径 | `/api/registry/packages/{name}/star` |
| 认证 | 需要 |
| 用途 | 取消收藏，幂等 |

收藏/取消收藏响应数据：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| star_count | 数值 | 是 | 该包最新收藏总数（包级聚合） |
| starred | 布尔值 | 是 | 当前用户是否已收藏 |

### 查看我的收藏

| 项目 | 说明 |
|---|---|
| 方法 | GET |
| 路径 | `/api/registry/my-stars` |
| 认证 | 需要 |
| 用途 | 分页查看当前用户收藏的包 |

响应数据为分页结构，`items` 中每项为包概要（`starred` 恒为 `true`）。

## 解析接口

### 解析版本规则

| 项目 | 说明 |
|---|---|
| 方法 | POST |
| 路径 | `/api/registry/resolve` |
| 认证 | 根据包可见性决定 |
| 用途 | 根据包名和版本规则解析实际版本 |

请求字段：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | 字符串 | 是 | 包名 |
| version_rule | 版本选择规则 | 否 | 版本选择规则，未提供时使用 latest |
| include_deprecated | 布尔值 | 否 | 是否允许匹配已废弃版本 |

响应数据：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | 字符串 | 是 | 包名 |
| version_rule | 版本选择规则 | 是 | 使用的版本规则 |
| resolved_version | 字符串 | 是 | 实际解析到的版本 |
| status | 版本状态 | 是 | 解析版本状态 |

### 解析依赖图

| 项目 | 说明 |
|---|---|
| 方法 | POST |
| 路径 | `/api/registry/dependencies/resolve` |
| 认证 | 根据依赖包可见性决定 |
| 用途 | 解析 expression 中的直接和间接依赖 |

请求字段：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| expression | 字符串 | 是 | 提示词计算表达式 |
| include_transitive | 布尔值 | 否 | 是否返回间接依赖 |
| error_strategy | 错误处理策略 | 否 | 依赖解析失败时的处理策略 |

响应数据：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| dependencies | 依赖列表 | 是 | 解析到的依赖 |
| graph | 依赖图 | 否 | 包之间的依赖关系 |
| warnings | 字符串列表 | 否 | 非阻断性问题 |

解析依赖图时必须检测循环引用，发现循环时返回依赖循环错误。

## 实时生成接口

### 根据 expression 生成提示词

| 项目 | 说明 |
|---|---|
| 方法 | POST |
| 路径 | `/api/registry/generate` |
| 认证 | 需要（WEB 域令牌） |
| 用途 | 提交 expression 并实时生成提示词内容；token 消耗记在登录用户下 |

请求字段：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| expression | 字符串 | 是 | 提示词计算表达式 |
| inputs | 映射 | 否 | 调用方输入参数 |
| cache_strategy | 提示词缓存策略 | 否 | 本次生成的缓存策略；未提供时由服务端配置 `cache.default_strategy` 决定，用户端门户不在界面传入 |
| error_strategy | 错误处理策略 | 否 | 表达式或依赖失败时的处理策略 |
| save_as_package | 布尔值 | 否 | 是否将结果保存为提示词包草稿 |
| package | Package 属性 | 条件必填 | 保存为包时使用的 package 属性 |

响应数据：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| content | 字符串 | 是 | 生成后的提示词内容 |
| dependencies | 依赖列表 | 是 | 实际解析到的依赖 |
| calculation | 计算记录 | 是 | 计算、缓存和 token 记录 |
| package | Package 属性 | 否 | 保存为包时返回的 package 属性 |

实时生成应优先使用短期缓存。包含敏感内容、超大文本或不可缓存标记的请求不应写入共享缓存。

## 模板渲染接口

### 渲染模板

| 项目 | 说明 |
|---|---|
| 方法 | POST |
| 路径 | `/api/registry/template` |
| 认证 | 需要（任意已认证令牌，WEB 或 MANAGER） |
| 用途 | 渲染整段模板，功能与 `glue template` 命令等价；供 CLI、Web 及脚本直接渲染模板而无需各自实现占位符扫描 |

请求约定：

- 请求体为**纯文本模板**，不包裹 JSON。客户端可直接以文件内容作为请求体，例如 `curl --data-binary @template.md`。
- 请求体大小受 `limits.request_body_bytes` 约束，模板长度受 `limits.template_length` 约束。
- 上下文变量经查询参数传入：`var.<key>=<value>`（同键取最后一个），等价于 `glue template --var key=value`。

渲染规则：

- 模板中的 `{{...}}` 占位符内部为 glue 表达式（提示词引用、字面量、变量、制作指令与组合运算符）。
- 服务端逐占位符独立调用「实时生成」求值并回填组装，每个占位符各自计缓存与 generation 记录；token 消耗记在登录用户下。
- 采用严格模式：任一占位符解析或求值失败即终止。

响应约定：

- 成功：直接返回渲染后的**纯文本**正文，`Content-Type: text/markdown; charset=utf-8`，不使用统一 JSON 外壳。
- 失败：返回统一 JSON 错误对象（如 401 未认证、400 模板为空 / 表达式非法 / 模板过长），便于客户端识别。

示例：

```bash
curl -s -X POST http://<host>/api/registry/template \
  -H "Authorization: Bearer <token>" \
  --data-binary @template.md
```

## 缓存接口

### 查看缓存信息

| 项目 | 说明 |
|---|---|
| 方法 | GET |
| 路径 | `/api/registry/cache` |
| 认证 | 需要管理权限或维护权限 |
| 用途 | 查看服务端计算缓存统计和缓存项 |

查询参数：

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | 字符串 | 否 | 按包名筛选 |
| expression_hash | 字符串 | 否 | 按表达式摘要筛选 |
| page | 数值 | 否 | 页码 |
| page_size | 数值 | 否 | 每页数量 |

### 清理缓存

| 项目 | 说明 |
|---|---|
| 方法 | DELETE |
| 路径 | `/api/registry/cache` |
| 认证 | 需要管理权限或维护权限 |
| 用途 | 清理服务端计算缓存 |

请求字段：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | 字符串 | 否 | 清理指定包相关缓存 |
| expression_hash | 字符串 | 否 | 清理指定表达式缓存 |
| expired_only | 布尔值 | 否 | 仅清理过期缓存 |

## 健康检查接口

### 服务状态

| 项目 | 说明 |
|---|---|
| 方法 | GET |
| 路径 | `/api/registry/health` |
| 认证 | 不需要 |
| 用途 | 查看 Registry 服务状态 |

响应数据：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| status | 字符串 | 是 | 服务状态 |
| version | 字符串 | 是 | Registry 服务版本 |
| time | UTC 时间 | 是 | 服务端时间 |

## CLI 对应关系

| CLI 命令 | Registry API |
|---|---|
| add | 搜索包、查看版本详情、下载版本内容、解析版本规则 |
| upgrade | 搜索包、解析版本规则、下载版本内容 |
| create | 本地创建时不访问 Registry；非本地且保存远程草稿时使用发布或生成接口 |
| template | 本地模式用 SDK 本地求值；远程模式逐 `{{...}}` 占位符调用实时生成（服务端 `/template` 提供等价的整模板渲染） |
| cache | 查看缓存信息、清理缓存 |
| info | 查看包概要、查看版本详情、当前身份 |
| publish | 发布包版本、解析依赖图 |
| login | 登录、当前身份 |
| version | 服务状态 |

## 安全要求

- 发布、废弃、私有包访问和缓存管理必须校验身份与权限。
- Registry 不信任客户端传入的 dependencies，应根据 expression 重新解析。
- 认证凭据不得出现在 URL、日志、package 内容、计算缓存或错误详情中。
- 实时生成接口应限制请求大小、调用频率和最大依赖深度。
- LLM 调用产生的 token 用量应记录到计算记录，但不应泄露其他用户输入。
- 包内容下载应返回校验摘要，CLI 可用于验证本地 repository 内容完整性。

## 错误处理

常见错误码见 [dicts.md](dicts.md) 中的“Registry 错误码”定义。

| 场景 | 处理要求 |
|---|---|
| 包不存在 | 返回包不存在错误，附带包名 |
| 版本不存在 | 返回版本不存在错误，附带版本规则和可用版本摘要 |
| 版本冲突 | 发布时返回版本冲突错误，不覆盖已有版本 |
| 依赖解析失败 | 返回失败依赖、版本规则和失败原因 |
| 依赖循环 | 返回循环路径，终止解析或生成 |
| 权限不足 | 返回权限错误，不暴露私有资源详情 |
| 表达式错误 | 返回表达式错误位置和说明 |
| 生成失败 | 返回生成失败原因和可重试提示 |
