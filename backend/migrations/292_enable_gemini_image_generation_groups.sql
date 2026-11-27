-- 对齐官方 0.2.18 的历史 Gemini / Antigravity 生图权限默认值。
-- 用户已批准该行为扩展；Composite / OpenAI 不在本迁移范围。
UPDATE groups
SET allow_image_generation = true
WHERE platform IN ('gemini', 'antigravity')
  AND allow_image_generation = false;
