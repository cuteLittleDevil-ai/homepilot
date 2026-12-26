# 走廊照明设备资料核对

> 2026-12-26 · 只读调研 · [目录模型 v0.2](catalog-data-model.md) · [22 个 MIoT 候选](../../testdata/hallway/xiaomi-miot.json) · [13 条商品样本](../../testdata/hallway/cn-pilot.json)

**结论**　两个社区项目的指定清单合计命中 8/22 个 MIoT 标识。其中 6 个有零售型号线索。按国行、具体两端、平台、接入模式和版本条件同时核实，可直接发布的米家原生配对为 0 组。不能把剩余 14 个标成不兼容。当前缺口集中在米家原生接入、自动化条件和动作的适用范围。

## 数据源与统计口径

下列链接固定到本次读取的提交。仅分析文本、清单和字段，不运行外部代码。计数以行、文件或标识为单位，不相加推算商品数。许可记录用于判断本项目如何取材，不代表第三方资料均可再次发布。

| 来源 | 实际覆盖 | 使用边界 |
| --- | --- | --- |
| [XiaomiGateway3 清单](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/DEVICES.md) · [定义](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/custom_components/xiaomi_gateway3/core/devices.py) | 563 行中网关 5、Xiaomi Zigbee 104、BLE 126、其他 Zigbee 42、Mesh 284、Matter 2。品牌列忽略大小写后 Xiaomi 106 行、Aqara 91 行 | [MIT](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/LICENSE.md)。清单按集成分类，不提供 5 个网关与所有设备的配对矩阵 |
| [小米官方 HA 集成](https://github.com/XiaoMi/ha_xiaomi_home/blob/75b3acb6325a3a8d295688b13904737d6738a6a5/doc/README_zh.md) · [规格结构](https://github.com/XiaoMi/ha_xiaomi_home/blob/75b3acb6325a3a8d295688b13904737d6738a6a5/custom_components/xiaomi_home/miot/miot_spec.py) | 用于理解属性、事件、动作和本地模式条件。[2S 事件讨论](https://github.com/XiaoMi/ha_xiaomi_home/issues/1081)只说明 HA 侧事件使用方式 | [小米专用许可](https://github.com/XiaoMi/ha_xiaomi_home/blob/75b3acb6325a3a8d295688b13904737d6738a6a5/LICENSE.md)限定非商业 Home Assistant 用途。仅作概念核对，不引入代码、接口实现或数据包 |
| [blakadder 的 P1 条目](https://github.com/blakadder/zigbee/blob/d96e8aaf72ecdad807d3930900d9c8433051d2b4/_zigbee/Aqara_RTCGQ14LM.md) | 仓库树中 _zigbee/ 下 2691 个 Markdown 文件，Aqara_ 前缀 104 个、Xiaomi_ 前缀 19 个。P1 条目区分产品号、Zigbee 标识和第三方平台 | 同时存在 [MIT](https://github.com/blakadder/zigbee/blob/d96e8aaf72ecdad807d3930900d9c8433051d2b4/LICENSE) 和 [EPL 2.0](https://github.com/blakadder/zigbee/blob/d96e8aaf72ecdad807d3930900d9c8433051d2b4/LICENSE.md)，适用范围待核。仅记链接与差异，不镜像条目 |
| [Zigbee 转换器](https://github.com/Koenkk/zigbee-herdsman-converters/blob/981368692af35be94a673d5a5f592a818fa99870/src/devices/lumi.ts#L2266-L2369) | 对 13 个商品号精确命中 RTCGQ13LM、RTCGQ14LM、RTCZCGQ11LM。可核对 P1 的 Zigbee 标识与适配能力 | [MIT](https://github.com/Koenkk/zigbee-herdsman-converters/blob/981368692af35be94a673d5a5f592a818fa99870/LICENSE)。限制在具体转换器和对应集成 |
| [hass-xiaomi-miot 适配规则](https://github.com/al-one/hass-xiaomi-miot/blob/aab0a99ce8c0a9cde1f4c003b64df8bc5a327846/custom_components/xiaomi_miot/core/device_customizes.py#L2587) · [本地清单](https://github.com/al-one/hass-xiaomi-miot/blob/aab0a99ce8c0a9cde1f4c003b64df8bc5a327846/custom_components/xiaomi_miot/core/miot_local_devices.py#L900-L908) | 两份文件合并精确命中 2/22，特定适配项命中 1 个，已包含在本地清单内 | [Apache 2.0](https://github.com/al-one/hass-xiaomi-miot/blob/aab0a99ce8c0a9cde1f4c003b64df8bc5a327846/LICENSE)。项目内本地控制记录不能证明米家原生配对 |

## 候选对照

只用 models 内的完整 id 与 DEVICES.md 的 Model 列按逗号拆分后的值、另两份 Python 文件中的精确字符串键或列表项求交。忽略通配规则、近似名称、注释及 excluded 条目。另对 13 个零售型号核对转换器和 Zigbee 文件名。未将第三方记录写回样本。

| MIoT 标识 | 候选信息 | 审核判断 |
| --- | --- | --- |
| xiaomi.motion.pir1 | [人体传感器 2S](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/DEVICES.md#L254)，XMPIRO25XS | 交叉检查移动事件。不得把事件推成持续有人状态 |
| xiaomi.sensor_occupy.03 | [人在传感器](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/DEVICES.md#L216)，XMOSB01XS | 存在状态与移动事件独立核实 |
| xiaomi.switch.pro1、pro2、pro3 | [三款开关](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/DEVICES.md#L507-L512)，依次为 XMQBKG04LM、XMQBKG05LM、XMQBKG06LM | 分规格、分通道核对。后两个标识沿用 xiaomi.switch 前缀 |
| xiaomi.switch.w2 | [双开](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/DEVICES.md#L506)，XMS01BXS | 不与 Pro 双开合并 |
| xiaomi.sensor_occupy.p1 | 适配规则与本地清单均出现 | 保留具体传感服务实例，不与 Aqara P1 按名称合并 |
| xiaomi.light.ceil01 | 本地清单注释提到 mesh，样本 protocolHint 为 Wi-Fi | 待查用途、版本和是否多协议。注释不足以改写配网或免网关结论 |

上述 XiaomiGateway3 的 6 行有 36 个实体标签，去重后 23 种。与本地 101 条接口声明的粒度不同，不将标签和接口直接相加。另有 1 条本地 GATEWAY_HINT。该线索指向中枢网关，不能替换为多模网关 2。

## 进入 G01 的验收场景

| 输入 | 应观察到的判断 | 禁止推断 |
| --- | --- | --- |
| [XiaomiGateway3 支持范围](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/README.md#L9-L17)中的 DGNWG02LM、ZHWG12LM | 对该集成单独记录限制 | 把集成不支持写成米家或 Aqara Home 均不支持 |
| [网关清单](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/DEVICES.md#L11-L15)有 lumi.gateway.mcn001，人体传感器清单有 xiaomi.motion.pir1 | 前者出现国行 DMWG03LM 映射线索。保留 excluded 中的品牌疑问，两端仍待配对核实 | 笛卡尔积生成 PAIRS_WITH，或把 xiaomi.gateway.hub1 当成同一网关 |
| [RTCGQ13LM](https://github.com/AlexxIT/XiaomiGateway3/blob/65f7249901803b40ef0c58e717754f5220c9f273/DEVICES.md) 标注 EU，现有商品样本为 CN | 区分地区，保留两份来源 | 同号跨区继承 |
| [E1 商品页](https://www.aqara.cn/Motion-Sensor-E1_spec.html) 的 RTCGO15LM 与[第三方记录](https://github.com/blakadder/zigbee/blob/d96e8aaf72ecdad807d3930900d9c8433051d2b4/_zigbee/Aqara_RTCGQ15LM.md)的 RTCGQ15LM | 保留 O 与 Q 的原文，等待铭牌或说明书核对 | 自动纠错合并或把两份社区记录视作厂商确认 |
| 已有国行灯具，出现可写 on 属性，平台侧缺少自动化动作证据 | 保留接口级能力，开灯动作待核实 | 单靠接口声明确认平台联动 |

**第一条真实链路的核对顺序**　优先核实人体传感器 2S、用户已有网关和可由米家控制的灯。先补各端国行零售型号与技术标识的厂商依据，再逐项核对明确支持的网关、移动事件、夜间条件和开灯动作。每段记录地区、固件适用范围与证据位置。任何关键段缺失时保持待确认，不能计入 T22 完成数。
