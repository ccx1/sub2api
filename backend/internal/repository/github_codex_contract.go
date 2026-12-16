package repository

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 只读固定发布标签下的公开文件。复用更新代理，不携带 GitHub 或业务凭据。
func (c *githubReleaseClient) FetchCodexContract(ctx context.Context, version, path string) ([]byte, error) {
	if version == "" || version != service.NormalizeCodexClientVersion(version) || strings.Contains(version, "-") {
		return nil, fmt.Errorf("invalid stable release")
	}
	switch path {
	case "codex-api/src/common.rs", "codex-api/src/sse/responses.rs", "models-manager/models.json":
	default:
		return nil, fmt.Errorf("unsupported contract source")
	}
	url := "https://raw.githubusercontent.com/openai/codex/rust-v" + version + "/codex-rs/" + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := cloneHTTPClient(c.httpClient)
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release source HTTP %d", resp.StatusCode)
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if len(data) > limit {
		return nil, fmt.Errorf("release source too large")
	}
	return data, err
}
