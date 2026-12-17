<README.md>
@README.md
</README.md>

## 目录说明
### 后端服务(hub-server/)
模块描述: 系统后端服务功能实现,提供api给cli,web,manager实现业务功能。
模块类型: 后端服务。
技术栈：go1.26, gorm, 数据库:mysql8|sqlite|postgresql, 部署:docker, 打印日志:slog, 命令行参数:cobra
部署: 编译docker镜像, 容器中启动.
技术要求:
- 修改数据库先修改数据库设计，gorm自动变更数据库结构。
- 需要打印debug日志，便于调试。
编译环境:
- GOPROXY="https://goproxy.cn,direct"

> 详细要求参考docs/design/app-server.md

### 提示词工具库(prompts-sdk/)
模块描述: 提示词表达式解析、执行,提供给server和cli使用。
模块类型: go库
技术栈: go1.26 打印日志:slog
编译环境:
- GOPROXY="https://goproxy.cn,direct"

> 详细要求参考docs/design/sdk.md

### 命令行客户端(cli/)
模块描述: hub命令行客户端
模块类型: 命令行工具,类似命令：npm
技术栈: go1.26 打印日志:slog, 命令行参数:cobra
编译结果: linux,mac,windows
CICD: 代码提交，github workflow自动编译不同环境的版本。
编译环境:
- GOPROXY="https://goproxy.cn,direct"

> 详细要求参考docs/design/app-cli.md

### 用户端门户(web/)
模块描述: 用户端界面，用户搜索、浏览、查看、制作提示词的界面
模块类型: 前端项目

**前端技术栈**
Reactjs,TypeScript,TailwindCSS,Vite,UI Components(shadcn-ui),icons(lucide-react),Zustand,Recharts,i18next

**前端技术要求**
- 前端所有用到的编码统一通过后端数字典api加载，数据字典由后端统一管理，有的支持动态可配置，禁止在前端代码中硬编码。
- 禁止使用浏览器原生对话框、提示框、下拉框、按钮等组件，使用react组件。
- 下拉框列表记录如果比较多，需要支持搜索。
- 用户页面不要显示技术实现相关描述。

> 详细要求参考docs/design/app-web.md

### 管理界面(manager/)
模块描述: 系统管理界面, 运营管理功能。
模块类型: 前端项目

**前端技术栈**
Reactjs,TypeScript,TailwindCSS,Vite,UI Components(shadcn-ui),icons(lucide-react),Zustand,Recharts,i18next

**前端技术要求**
- 前端所有用到的编码统一通过后端数字典api加载，数据字典由后端统一管理，有的支持动态可配置，禁止在前端代码中硬编码。
- 禁止使用浏览器原生对话框、提示框、下拉框、按钮等组件，使用react组件。
- 下拉框列表记录如果比较多，需要支持搜索。
- 用户页面不要显示技术实现相关描述。

> 详细要求参考docs/design/app-manager.md

### 项目文档(docs/)
- `design/`: 设计文档，README.md(设计总体说明);dicts.md(数据字典全局定义);prompts.md(提示词制作规则);sdk.md(提示词处理sdk);api.md(api总体设计说明);db.md(数据库设计总体说明);app.md(应用总体设计说明);模块设计文件名:{db|app|api|open|ui...}-{模块名}.md, db-数据库设计, app-应用功能设计, ui-文本ui设计(文本线框图);
- `guides/`: 系统使用手册
- `test/`: 测试相关文档，cases:案例, logs:测试记录, reports:测试记录

### 项目过程记录(.project/)
项目过程记录目录

#### 项目过程记录(.project/plans)
- 项目计划, 文件命名规范:{app|模块名}-计划名.md
- `done/`: 完成的计划放到这个目录下

#### 项目过程记录(.project/issues)
- 项目需求和问题, 文件命名规范:{bug|feature|refactor|improve|doc}-{app|模块名}-{issue name}.md
- `fixed/`: 解决了的issue，移动到`fixed`目录下
- `closed/`: 确认完成的issue, 移动到`closed`目录下

### 应用配置规范（模板）

#### 基本要求
- 应用须同时支持：配置文件、环境变量、命令行参数三种配置方式。
- 环境变量前缀：`HUB_`
- 配置优先级（高 → 低）：命令行参数 > 环境变量 > 配置文件 > 代码中默认值。
- 所有配置文件中的配置项均可通过环境变量和命令行参数覆盖。
- 具体应用名：未提供（环境变量前缀已指定为 `HUB_`）。
- 配置文件路径/名称：未提供。
- 配置项清单及默认值：未提供。

#### 配置文件
- 支持格式：YAML、JSON、TOML。
- 配置项：未提供（所有配置参数均须支持环境变量与命令行参数覆盖）。
- 默认值：未提供。

#### 环境变量配置
- 命名规则：以 `HUB_` 开头。
- 层级映射：双下划线 `__` 表示配置层级中的点号 `.`。
- 示例：`HUB_LLM__MODEL="deepseek-v4-flash"` 对应 `llm.model="deepseek-v4-flash"`。
- 数组类型：使用 `__数组元素位置__` 指定下标，例如 `__0__`、`__1__`。
- 数组示例：具体配置项未提供，占位形式为 `HUB_<配置项>__0__=<值>`。

#### 命令行参数配置
- 所有配置文件中的配置项均可通过命令行选项指定。
- 格式：`--key` 或 `--object-key {值}` 或 `--object-key=值`。
- 层级映射：横杠 `-` 表示配置层级中的点号 `.`。
- 示例：`--llm-model deepseek-flash` 等价于设置 `llm.model=deepseek-flash`。
- 数组类型：使用多个相同参数选项依次指定元素，例如 `--array val1 --array val2`。
- 数组示例中的具体配置项：未提供。

#### 待补充信息
- 具体配置项及其层级：未提供。
- 各配置项类型、默认值、是否必填：未提供。
- 配置文件默认查找路径：未提供。
- 数组类型配置项名称及元素类型：未提供。

## 部署规范

### k8s
**helm安装应用charts规范**
- 文件secrets挂载到容器,values中加secretVolumes列表，登记到列表中的secret自动挂载到pod文件目录中. [{name: my-secret, mountPath: /mount/to/my/location}]
- 配置参数环境变量配置，可以使用明文，或者引用secrets
- secret单独创建，在values中引用，不应该在values配置secrets的值。
- 环境变量配置应该分两个:env和customEnv；env下面的环境变量名自动转大写，加前缀；customEnv下的key原样加到pod环境变量配置中。
- 自定义ConfigMaps: extraConfigMaps:[{name: my-config-map,mountPath: /mount/to/my/location}]
- 自定义k8s Objects: extraObjects:[{apiVersion: configuration.konghq.com/v1, kind: KongClusterPlugin ...}]

## 设计注意事项(docs/design)
- 设计模块结构清晰，层次、职责、关系分明，避免多模块实现相似功能，避免类型的多处重复定义。
- 各个文档,由父级文档综述结构和关系,子文档只要讲清楚自己的内容,不要再描述全局关系；过度冗述，导致重复，修改时需要多处调整，增加后期维护成本。
- 用自然语言或图形描述设计(mermaid|svg|drawio|plantuml等文本绘图语言)，不应出现代码实现说明，尽量使用图形和表格表达设计。
- 设计文档命名：
  - README.md: 设计总体说明
  - dicts.md: 数据字典全局定义
  - api.md: api总体设计说明
  - db.md: 数据库设计总体说明
  - app.md: 应用总体设计说明
  - 模块设计文件名:{db|app|api|open|ui}-{模块名}.md, db-数据库设计, app-应用功能设计, ui-文本ui设计(文本线框图); 
- 调整设计(`docs/design/`)子模块设计时，同步更新相关全局设计文档`docs/design/{db|api|app...}.md`和`docs/design/README.md`

## 注意事项
- 这是用于实际生产的代码，用工程化的方法设计和开发，不要用写demo的方式(硬编码测试数据、硬编码参数等临时方法)实现代码，要考虑正确性、可维护性、可靠性、安全性、性能、容错性、易用性、美观性、可扩展性、适应性、灵活性、兼容性、交互体验等工程项目基本特性要求。
- 根据设计实现代码，根据用户需求->分析现有设计和实现->调整设计->设计review->实现代码->验证代码->代码review。
- 不确定的部分不要随意推断和创造，提示用户补充必须的信息。
- 发现提示词或设计文档中有逻辑矛盾的部分，应该提示用户，经用户确认后更新提示词或文档后再调整实现。
- 项目全局README.md内容:项目介绍、系统安装、配置相关方法，不要将系统设计相关内容放到此文件，设计内容应该放到`docs/design`目录的对应设计文档中。项目概要、安装、配置发生变化时，需要同步修改项目的README.md。
- 各模块的逻辑实现以系统能够正确、稳定运行为目标，不要整一些不实用、不解决问题的乱七八糟解释。
- 计模块结构清晰,层次、职责、关系分明，避免多模块实现相似功能，避免类型的多处重复定义.
- 禁止使用如：不代表、不声称、不等同于、不只取等防御性措施。
- 设计描述应该简洁、明确、直接，简洁就是美，拒绝冗繁，禁止空话、套话。
- 禁止私自添加过度多余的画蛇添足的逻辑和步骤，避免无谓的复杂化，使系统丧失灵活性。
- 修改代码时，综合分析相关模块现有实现，进行完整的修改，避免导致只修改了一部分逻辑。
- 修改代码后需要自行检查和验证。
- 不要在代码中写死固定值,应该使用配置参数，配置参数设置默认值。
- 代码中应该是最终的逻辑和状态,不应该出现中间的思考或临时过程；禁止把尝试、摸索、调试等中间临时过程中的说明写到代码中。
- 禁止把参考系统的信息、名称等写到系统代码和注释中。

