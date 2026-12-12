/**
 * Codex 0.164 checks a static actor header when registering its native image
 * extension for a custom API-key provider. The marker is not a credential;
 * requests authenticate with the provider's normal bearer token.
 */
export function buildCodexApiKeyAuthConfig(apiKey: string): string {
  // TOML 基本字符串不允许未转义的 DEL；其余控制字符由 JSON 转义。
  // eslint-disable-next-line no-control-regex
  const token = JSON.stringify(apiKey).replace(/\x7f/g, '\\u007f')
  return `requires_openai_auth = false
experimental_bearer_token = ${token}
http_headers = { "x-openai-actor-authorization" = "local-image-extension" }`
}
