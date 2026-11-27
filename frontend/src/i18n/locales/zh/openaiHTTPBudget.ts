export default {
  title: 'HTTP 上传超时', inherit: '继承默认设置', disabled: '禁用上传超时', custom: '自定义上传超时', seconds: '秒（1–1800）',
  hint: '仅影响本机 OpenAI HTTP 出站。上传完成后不限制正常长流；0 表示禁用，清除覆盖后跟随默认或全局设置。',
  invalid: 'OpenAI 上传超时必须是 0–1800 的整数'
}
