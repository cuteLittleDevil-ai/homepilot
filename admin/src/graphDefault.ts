// The same product is indexed by MIoT model in KG-RAG and by name plus SKU in LightRAG.
export const defaultDevice = {
  model: 'xiaomi.switch.pro3',
  name: '小米智能开关2 Pro(单开)白色',
  sku: 'XMQBKG06LM',
}

export const defaultEntity = defaultDevice.name + defaultDevice.sku
