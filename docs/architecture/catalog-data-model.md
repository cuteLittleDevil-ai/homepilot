# HomePilot 公共设备目录数据模型

> v0.2 · 2026-12-26 · 目录表与 MIoT 图投影已实现，其他业务关系按下文规划
>
> [产品需求 §6](../product/prd-homepilot.md) · [宪章](constitution.md) · [走廊照明规格](../specs/001-hallway-lighting/spec.md) · [技术方案 §3](../specs/001-hallway-lighting/plan.md)

从「已有一盏灯和一个网关，还缺哪个传感器」出发，目录需要回答三个问题。用户手里的具体规格是什么？证据能否逐段证明联动？本次计算采用哪条价格记录？

PostgreSQL 保存公共资料、审核决定和历史快照。Neo4j 从同一快照投影出可查询的有向关系。Go 将家庭条件与公共资料临时组合，复核硬条件、预算和购买数量。阶段 A 先核对小米、米家，保留 Aqara 的型号与平台隔离能力。

本版根据[五个 GitHub 数据源核对记录](catalog-sources.md)调整为 12 张逻辑表。商品系列和规格合存，协议、角色、平台和跨系统标识显式关联。设计覆盖现有样本，迁移版本 001 已实现，现有样本仅进入待审核区。

## 1. 先分清五种身份

| 对象 | 标识 | 示例与用途 |
| --- | --- | --- |
| 商品型号 | model_id | 稳定内部 ID。展示名称或营销简称可能重复 |
| 可选规格 | variant_id | 一种具体市场、零售型号与规格的组合。报价和兼容判断都指向这一层 |
| 接口型号 | miot_model + spec_urn | 如 xiaomi.switch.pro3。URN 保留完整规格版本，不能据此直接填国行 SKU |
| 接口成员 | spec_urn + siid + member_kind + iid | 服务实例、属性或事件或动作、成员编号。相同功能可以出现在不同通道 |
| 家庭实物 | instanceId | 会话内的某一件设备。两件同款实物可在不同房间，均不进入公共目录 |

外部事件继续使用 Plan 的 `modelId + variant`。目录为每个型号维护稳定的 variant_code，二者共同解析到 variant_id。只有一个规格时也显式使用已登记的代码。未知规格不得默认选首条。更正名称不更换 ID，替换硬件版本须重新核对证据。

**真实样本的约束。** `xiaomi.switch.pro3` 的开关属性 iid 都是 1，siid 分别是 2、3、4。必须保留三个接口。查询候选时按规格去重，计算购入数量时按独立实物计数。T2 灯带的 3 米版 LGYCDD02LM 与 5 米版 LGYCDD03LM 各自定价。同一页面出现两款不能据此合并。

## 2. PostgreSQL 逻辑表

建议采用完整版本快照。阶段 A 目录较小，每次发布复制本版有效记录，换取简单的历史重放和撤销语义。下列为逻辑字段约定，迁移另行评审。

**通用约定**　内部 ID 用 text，版本号用 bigint，时间用 timestamptz，金额用 bigint 分。下文 V 表示 release_id。除采集、版本两张表外，每张表的主键都以 V 开头，快照内部引用同时带 V，禁止跨版本拼接。业务标识跨版本稳定。关键匹配条件用独立列，JSONB 仅承载原始条目、非关键参数及结构化范围。

### 2.1 采集、审核与发布

| 表与主键 | 主要字段 | 规则 |
| --- | --- | --- |
| collection_items (batch_id, item_key) | item_kind, payload, source_url, captured_at, review_status, reviewed_at, review_note | 一个可单独审核的条目一行。相同键同内容重放无副作用，内容变化另开批次 |
| catalog_versions (release_id) | parent_id, published_at, is_current, graph_status | parent_id 指向前版。图状态 pending、ready 或 failed，状态变化不改变快照内容 |
| evidence (V, evidence_id) | batch_id, item_key, source_kind, url, locator, captured_at, usage_scope, excerpt, scope_note | 引用已批准的采集条目。保存可定位段落、必要摘要、使用范围和适用限制 |

采集状态为 pending、approved、rejected、revoked。按条审核，批准一条事实不自动批准同页其余内容。未识别 SKU、网关提示、来源权限不清或未解决的矛盾留在采集区；若新资料动摇现行结论，暂停受影响的承诺并重算。核实后另建带原始条目引用的审核条目，原始内容不覆盖。撤销和对应新版本发布须在同一事务完成。

### 2.2 商品与接口

| 表与主键 | 主要字段 | 规则 |
| --- | --- | --- |
| devices (V, variant_id) | model_id, variant_code, brand, display_name, category, aliases, region, retail_model, hardware_revision, power, specs, independent_units, evidence_id | 一行一个可售规格。唯一 (V, model_id, variant_code)。同一 model_id 的品牌和系列名一致，独立设备数为正整数 |
| device_identifiers (V, binding_id) | variant_id, namespace, raw_value, normalized_value, spec_urn, evidence_id | 分开存 MIoT 型号、Zigbee 型号、蓝牙产品 ID 和其他市场别名。MIoT 绑定须带完整 URN。一个标识命中多规格时返回候选集 |
| protocols (V, protocol_id) | code, layer, name, evidence_id | code 唯一范围为同版。区分 Wi-Fi、BLE、Bluetooth Mesh、Zigbee、Thread 与 Matter，跨层标准可并存 |
| device_protocols (V, interface_id) | variant_id, protocol_id, protocol_version, role, purpose, frequency, evidence_id | 每条描述一种用途与角色。网关的 Wi-Fi 上行、蓝牙配网、Zigbee 协调器分别记载。未知角色不得用于肯定匹配 |
| device_capabilities (V, spec_urn, siid, member_kind, iid) | service_code, member_code, access, value_format, parameters, evidence_id | member_kind 取 property、event、action。保留读写通知权限、单位、值域及动作入参。事件不能推测为可写属性 |
| platforms (V, platform_id) | name, region, evidence_id | 区分米家、Aqara Home、独立运行等执行环境。未知平台不能匹配任意平台 |

发布前按品牌、地区、规范化零售型号、硬件版本和规格代码检查重复。硬件版本未知时显式标为未核实，不能用空值规避重复检查。多通道接口由完整成员键辨别。MIoT 接口成员仅作技术提示，无需人工审核。沿用的 pending、approved 状态不参与商品审核进度。发布时仅投影通过来源与字段校验且未被历史拒绝或撤销的声明，无可用声明也不阻塞已核实的商品。未绑定的接口不能生成商品候选。普通灯具或独立夜灯可直接有能力证据，无须伪造 MIoT 标识。

标识查找按 (V, namespace, normalized_value) 建普通索引，保留大小写及原始值，仅按命名空间明确规则规范化。禁止自动替换 O/Q、截断后缀或将厂商标签视为零售品牌。MIoT 成员通过同版 spec_urn 关联审核过的绑定，同一标识多个规格时必须再验地区和硬件版本。仅凭第三方适配名不生成新商品。

### 2.3 判定事实与公共价格

| 表与主键 | 主要字段 | 规则 |
| --- | --- | --- |
| device_relations (V, fact_id) | subject_id, relation, object_id, platform_id, capability, value, verdict, protocol_id, via_gateway_id, integration, mode, conditions | 主体、对象设备及网关均引用具体 variant_id。平台另用外键。一个事实只表达一个可核实断言 |
| relation_evidence (V, fact_id, evidence_id) | 无额外字段 | 每个事实至少一条依据，允许一份资料支持多个断言，保留相反断言各自来源 |
| device_prices (V, price_id) | variant_id, amount_fen, currency, channel, observed_at, is_reference, evidence_id | 金额非负且不超过安全整数，阶段 A 仅 CNY。每版每规格最多一条参考价，其他为历史观察 |

**适用范围**　平台表示用户在哪个系统建立规则，integration 表示实际接入实现，mode 表示运行方式。例如米家原生、Home Assistant 通过官方集成、Home Assistant 通过 XiaomiGateway3 必须分开。每条平台关系记录其适用实现、工作模式和必要的接口版本。无明确范围不作通配。固件条件保存在 conditions.firmware 数组，每项保留作用对象 subject、object 或 gateway、比较规则、上下界和是否含边界。Go 校验结构，不能识别的条件返回待确认。

**断言如何表达。** verdict 取 supports 或 denies，缺记录代表缺证据。读取失败由查询层单独返回。独立夜灯的光暗触发为自身能力，15 秒熄灯为独立数值断言，不能转写成上报「无人」事件。零线等安装前提按 requires_installation 保存，家庭实际是否有零线仅由会话提供。

| relation | 必需端点或条件 | Go 核对内容 |
| --- | --- | --- |
| has_capability、requires_installation | 主体和 capability，必要时带 value | 独立能力、安装要求与参数 |
| requires_gateway | 主体、平台、所需网关类别或具体对象 | 必需依赖、明确免网关或未核实。缺边不能推断免网关 |
| supports_platform | 主体、平台、实现与接入方式 | 判断能否直连、经网关或桥接。仅凭平台可见不能推断自动化可用 |
| pairs_with | 主体、具体网关对象、平台、协议 | 同协议无法代替接入证据 |
| emits_on | 主体、平台、事件名，依赖指定网关时带 via_gateway_id | 区分移动、持续存在与无人事件 |
| supports_condition | 主体、平台、条件名 | 核对该设备在该平台可用的夜间规则，区分暗光与时间窗 |
| controllable_on | 主体、平台、动作名 | 灯具的开灯动作必须有对应平台依据 |

支持与明确否认分别保存，不按端点覆盖。未限定固件须有资料支持该适用范围，不能用缺失版本扩大范围。A22 的 2.0 下界作用于 G，不能应用到 S。仅明确记录「仅限 2.0 及以上」时才可判定 1.9 不支持，单纯缺少低版本资料应返回待确认。

**接入判定顺序**

1. 先选目标平台、地区与实际接入方式。独立感应灯按自身能力判断。只有明确直连依据时才跳过网关要求。通过 Wi-Fi 接入路由器的台灯不必与传感器共用协议。
2. 对依赖网关的设备，按协议层、用途、角色和版本筛出候选。两个 Wi-Fi 客户端、只用于配网的 BLE 与长期通信、BLE 与 Bluetooth Mesh 都不可直接互推。角色或版本不明时列缺口，不从缺边推断明确不支持。
3. 要确认配对，核对同版具体两端的 pairs_with 及其适用条件。只允许已审核的型号对，或由明确列出适用型号和例外的官方规则展开并保留规则证据。网关与子设备分别出现在支持清单不构成配对证据。依赖的网关必须是家庭已确认的实物。
4. 分别核对触发事件、平台条件和执行动作。两端允许不同接入实现，但各自须明确接入同一目标平台并能参加该自动化。仅设备声明或平台适配都不足以承诺联动。存在硬冲突优先排除，证据相互矛盾则并列来源待确认。
5. 例如家庭已有网关和 Wi-Fi 台灯，问是否只买人体传感器。先核对灯能否接受平台开灯动作，再核实传感器到该网关的接入和事件上报。缺少任一段则点名缺口。已有网关与灯之间无需虚构一条直接控制边。

**价格规则。** 参考价由审核发布时明确选定，用部分唯一索引约束 (V, variant_id) WHERE is_reference。无记录时缺价，0 分是有效报价。observed_at 可空，不以采集时间冒充报价日期。用户覆盖和安装费留在咨询内存，移除覆盖后重新读取同规格参考价。价格历史按 price_id 去除跨快照重复。

**查询索引。** 优先覆盖当前版本下的品牌与零售型号、接口型号到规格、事实主体与平台及关系、反向网关对象、证据到事实、规格与报价时间。先利用主键前缀，新增索引前在真实查询上核对执行计划。

## 3. Neo4j 投影

内部评估默认通过 Docker Compose 启动 PostgreSQL 和 Neo4j Enterprise 2026.11.0 评估版。可设置 `HOMEPILOT_GRAPH=desktop` 切换到本机 Desktop 实例。两个实例各自使用独立的 `homepilot` 图库。图谱使用 [Cypher 25 图类型](../../db/neo4j/001_graph_type.cypher)。下表包含已实现和规划中的路径。实际同步写入 OF_BRAND、DECLARES、CITES。SUPPORTS_PROTOCOL、SUPPORTS_PLATFORM、PAIRS_WITH 已定义端点和字段，尚未接入数据。其他路径待实现。当前 CITES 从目录证据按批次关联到设备，factId 使用 evidenceId，后续业务事实才使用 relation_evidence。

图中 `Model` 表示可选规格，键为 (version, variantId)，额外保存 modelId。其余节点为 Brand、Protocol、Platform、Capability、Evidence，键均为版本加业务 ID。能力节点按服务、成员类别、成员代码区分。接口声明与已验证业务能力使用不同关系。

| 路径 | 来源 | 保留的信息 |
| --- | --- | --- |
| (Model)-[OF_BRAND]→(Brand) | devices.brand | 仅按审核品牌分组 |
| (Model)-[SUPPORTS_PROTOCOL]→(Protocol) | device_protocols + protocols | interfaceId、protocolVersion、role、purpose、frequency、evidenceId |
| (Model)-[SUPPORTS_PLATFORM]→(Platform) | supports_platform | integration、mode 及必要的网关 |
| (Model)-[DECLARES]→(Capability) | device_capabilities | specUrn、siid、memberKind、iid、access、映射和成员证据 |
| (Model)-[PAIRS_WITH]→(Model) | pairs_with | 目标为指定网关，保留平台、协议、实现、固件范围和证据 |
| (Model)-[EMITS_ON / CONTROLLABLE_ON / SUPPORTS_CONDITION]→(Platform) | 同名判定事实 | 事件、动作或条件以及指定网关 |
| (Model)-[HAS_CAPABILITY / REQUIRES_INSTALLATION / REQUIRES_GATEWAY]→(Capability 或 Model) | 其余判定事实 | 具体依赖指向型号，类别依赖指向能力节点 |
| (Model)-[CITES]→(Evidence) | relation_evidence | 通过 factId 回查该型号的具体断言依据 |

业务边保存 version、factId、verdict、evidenceIds、integration、mode、protocolId 与固件条件摘要，按版本及事实编号幂等构建。DECLARES 用规格和完整成员键，CITES 用事实和证据编号。多条通道与冲突事实不能合并。只将已核实的绑定投影为 DECLARES。GATEWAY_HINT 不投影为接入关系。价格、家庭实物和用户数据不写图。

**查询示例一**　从网关反查用于子设备接入的 Zigbee 接口。仅得到协议候选。Go 再核对协议版本及实际配对依据，此处不构造 PAIRS_WITH。

```cypher
MATCH (g:Model {version: $v, variantId: $gateway})
      -[gr:SUPPORTS_PROTOCOL]->(p:Protocol {version: $v, code: 'zigbee'})
      <-[dr:SUPPORTS_PROTOCOL]-(d:Model {version: $v})
WHERE gr.version = $v AND dr.version = $v
  AND gr.role = 'coordinator' AND dr.role = 'end_device'
  AND gr.purpose = 'access' AND dr.purpose = 'access'
  AND d.variantId <> g.variantId
RETURN DISTINCT d.variantId, gr.interfaceId, dr.interfaceId
```

**查询示例二**　给定灯、传感器、平台和版本，找出同一平台上的事件与动作，返回两段事实供 Go 复核。参数为内部规格 ID，不传家庭标识。

```cypher
MATCH (s:Model {version: $v, variantId: $sensor})
      -[e:EMITS_ON]->(p:Platform {version: $v, platformId: $platform})
      <-[a:CONTROLLABLE_ON]-(l:Model {version: $v, variantId: $lamp})
WHERE e.version = $v AND a.version = $v
  AND e.integration = $sensorIntegration AND e.mode = $sensorMode
  AND a.integration = $lampIntegration AND a.mode = $lampMode
  AND e.capability = 'motion' AND a.capability = 'turn_on'
RETURN e.factId, e.verdict, e.viaGatewayId, a.factId, a.verdict
```

保留反向结论供冲突检测。再查 PAIRS_WITH 和 SUPPORTS_CONDITION，按同一平台和网关核对。图缺边、延迟或失败时回查 PostgreSQL。图路径只能提供候选事实，不能跳过安装、版本、依赖或预算检查。

## 4. 发布、失效与重放

1. 导入按批次拆为采集条目，校验来源、成员键和引用。模拟夹具仅进隔离测试环境。未知地区、未核实的映射和未经许可的资料不进入正式候选。
2. PostgreSQL 发布事务串行锁定 catalog_versions（包括首次发布），用 is_current 为真的部分唯一索引限制最多一版生效，无当前版时返回目录不可用，核实父版本，生成新版快照，检查外键、审核状态、证据覆盖及参考价唯一性。残缺则整体回滚。同事务取消旧版并启用新版时图状态为 pending。
3. 按版本构建 Neo4j。核对节点键、关系键、方向、证据集合和数量后标记 ready。失败可重建，不回滚可用的 PostgreSQL 版本。读请求只使用与自身快照相同且 ready 的图。
4. 读取使用只读可重复读事务。Go 先取同版快照，再释放连接。提交前检查当前版本，变化则丢弃旧结果并重算。持续变化返回 409，整库不可用返回 503。图服务单独不可用仍可用 PostgreSQL。
5. 撤销来源时按证据引用反查型号、绑定、成员、平台、价格和事实。仅保留其他有效证据仍足以支撑的断言，移除失效依赖并发布新版。旧版只用于显式历史重放，不能用于当前推荐。重放同时固定规则版本与脱敏输入。

## 5. 验证记录与实施边界

2026-12-26 使用 [MIoT 样本](../../testdata/hallway/xiaomi-miot.json) 在本地 PostgreSQL 17 和 Neo4j 5.26 做只读参数查询。未导入样本，未创建任何表、约束、节点或关系。

| 检查 | 结果 | 解释 |
| --- | --- | --- |
| PostgreSQL 将 edges 展开并筛选 DECLARES | 101 条，11 类能力 | 另有 1 条网关线索，不能算兼容证据 |
| 对比 source + target 与 source + siid + 成员类别 + iid | 59 对 101 | 本批每个接口型号一版，跨批次还须加入完整 spec_urn |
| Neo4j 对参数列表 UNWIND，筛选可写 light.properties.on | 14 个接口，12 个 MIoT 型号 | 不能据此断言 12 款国行灯已支持米家自动化 |

[国行样本](../../testdata/hallway/cn-pilot.json) 的 13 条记录按待审核商品处理。[小米子集](../../testdata/hallway/xiaomi-pilot.json) 引用其中 3 个型号，仅补充断言。22 个 MIoT 标识缺国行 SKU 映射，不能与 13 条直接相加统计。当前无真实价格可填。

第 3 节两条 Cypher 均通过 EXPLAIN。空图提示标签、关系类型和属性不存在，仍需在隔离测试图验证实际匹配结果。

另用 PostgreSQL 只读 VALUES 模拟 7 组接入条件。在固定主体和版本下，仅有协议、平台不符、集成不符、网关不符、双方均为终端的 5 组返回未知，同范围明确否认和支持的 2 组分别保留判定。7 组与预期一致。此检查只验证过滤思路，尚未验证实际外键、固件比较或 Go 决策。

**建库后再验收**　T02、T03 验证非法引用、重复参考价、发布中断与并发切版。G01 至 G03 验证多通道、图投影重建、版本滞后和证据回查。用 A19、A21、A22、A29 检查平台、冲突、固件与撤销，用 A10、A14、A30 检查缺价、零元和价格来源。上述只读结果不能代替迁移或图遍历测试。
