export default {
  title: '随机绘图题库', add: '新增题目', edit: '编辑题目', delete: '删除题目',
  prompt: '完整绘图提示词', criteria: '人工复核要点（每行一条）',
  hint: '仅管理员可维护。每次保存发布一个不可变修订；同一原定执行时间的计划固定使用同一修订。已有自定义题、糖果题和质量题保持原规则。绘图完成不代表质量评分通过。',
  deleteHint: '确认删除这道题？至少保留一道题。',
  review: '复核要点（{count} 条）', count: '共 {count} 道题',
  reload: '重新加载题库', loadFailed: '题库加载失败，请重试。', saveFailed: '题库保存失败。',
  conflict: '题库已被其他管理员修改，请重新加载后再编辑。', duplicate: '题目提示词不能重复。',
  invalidPrompt: '提示词需为 1–32000 个 UTF-8 字节，不得使用糖果题或包含空字符。',
  invalidCriteria: '最多填写 16 条要点，每条最多 512 个 UTF-8 字节且不能包含控制换行。',
  mode: '绘图题来源', randomMode: '从管理员题库随机选题', customMode: '自定义固定题',
  roundHint: '执行前按原定时间固定题库修订和题目，同轮账号使用相同题目。',
  manualHint: '开始时由服务器签发一道题，同一轮的所有并发请求复用题目及复核要点。题库更新后请开始新一轮。',
  pendingQuestion: '开始测试时从题库获取本轮题目。'
}
