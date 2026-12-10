package repository

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func opsErrorListSource(_ *service.OpsErrorLogFilter, where string) (string, string, string, string) {
	return "", "ops_error_logs e", where, "0"
}

// Aggregate the same filter over the full time window, before visual collapse.
// Rank dimensions in SQL and retain an Other bucket so the response is bounded
// without changing the denominator or dropping long-tail errors. Unassigned
// accounts/groups stay separate and do not consume an assigned entity's Top 10 slot.
func (r *opsRepository) queryErrorInsights(ctx context.Context, filter *service.OpsErrorLogFilter, where string, args []any) (*service.OpsErrorInsights, error) {
	query := `WITH dimensions AS MATERIALIZED (
 SELECT ` + opsEffectiveTypeSQL("e") + ` AS kind, e.account_id, e.group_id,
 COALESCE(NULLIF(e.requested_model,''), NULLIF(e.model,''), '') AS model,
 COALESCE(e.platform,'') AS platform, ` + opsReportClientStatusSQL("e") + ` AS client_status,
 NULLIF(e.upstream_status_code,0) AS upstream_status,
 ` + opsReportCodeSQL("e") + ` AS code,
 ` + opsReportCodeSourceSQL("e") + ` AS code_source,
 LEFT(` + opsReportReasonSQL("e") + `,1024) AS reason,
 md5(` + opsReportReasonSQL("e") + `) AS reason_key,
 ` + opsReportKeySQL("e") + ` AS report_key,
 ` + opsReportClassSQL("e") + ` AS class, e.created_at
 FROM ops_error_logs e ` + where + `), counts AS (
 SELECT 'types' AS dimension, COALESCE(kind,'') AS key, COUNT(*) AS n FROM dimensions GROUP BY kind
 UNION ALL SELECT 'accounts', COALESCE(account_id::text,''), COUNT(*) FROM dimensions GROUP BY account_id
 UNION ALL SELECT 'groups', COALESCE(group_id::text,''), COUNT(*) FROM dimensions GROUP BY group_id
 UNION ALL SELECT 'models', model, COUNT(*) FROM dimensions GROUP BY model
 ), ranked AS (SELECT *, ROW_NUMBER() OVER (PARTITION BY dimension ORDER BY n DESC, key) AS rank FROM counts WHERE dimension NOT IN ('accounts', 'groups') OR key <> ''),
 buckets AS (SELECT dimension, CASE WHEN rank <= 10 THEN key ELSE '__other__' END AS key, SUM(n)::bigint AS n FROM ranked GROUP BY dimension, CASE WHEN rank <= 10 THEN key ELSE '__other__' END
 UNION ALL SELECT dimension, key, n FROM counts WHERE dimension IN ('accounts', 'groups') AND key = ''),
 detail_counts AS (
 SELECT report_key AS key, reason_key, platform, account_id, group_id, model, client_status, upstream_status,
 code, code_source, reason, class, COUNT(*) AS count, MIN(created_at) AS first_seen, MAX(created_at) AS last_seen,
 CASE WHEN class='unknown' THEN 'unknown' WHEN account_id IS NULL THEN 'unassigned' ELSE 'assigned' END AS section
 FROM dimensions GROUP BY report_key, reason_key, platform, account_id, group_id, model, client_status, upstream_status, code, code_source, reason, class
 ), detail_ranked AS (
 SELECT *, ROW_NUMBER() OVER (PARTITION BY section ORDER BY count DESC, key) AS rank FROM detail_counts
 ), detail_visible AS (
 SELECT d.*, COALESCE(a.name,'') AS account_name, COALESCE(g.name,'') AS group_name
 FROM detail_ranked d LEFT JOIN accounts a ON a.id=d.account_id LEFT JOIN groups g ON g.id=d.group_id
 WHERE rank <= CASE WHEN section='assigned' THEN 10 ELSE 3 END
 )
 SELECT b.dimension, b.key, COALESCE(a.name, g.name, b.key), b.n, '' AS detail FROM buckets b
 LEFT JOIN accounts a ON b.dimension='accounts' AND a.id::text=b.key
 LEFT JOIN groups g ON b.dimension='groups' AND g.id::text=b.key
 UNION ALL SELECT 'details', key, '', count, row_to_json(d)::text FROM detail_visible d
 UNION ALL SELECT 'tails', section, section, SUM(count)::bigint, '' FROM detail_ranked
 WHERE rank > CASE WHEN section='assigned' THEN 10 ELSE 3 END GROUP BY section
 ORDER BY 1, 4 DESC, 2`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := &service.OpsErrorInsights{BalanceMode: filter.BalanceMode, Types: []service.OpsErrorInsightBucket{}, Accounts: []service.OpsErrorInsightBucket{}, Groups: []service.OpsErrorInsightBucket{}, Models: []service.OpsErrorInsightBucket{}, Details: []service.OpsErrorInsightDetail{}, Tails: []service.OpsErrorInsightBucket{}}
	for rows.Next() {
		var dimension, detail string
		var bucket service.OpsErrorInsightBucket
		if err := rows.Scan(&dimension, &bucket.Key, &bucket.Label, &bucket.Count, &detail); err != nil {
			return nil, err
		}
		switch dimension {
		case "details":
			var row service.OpsErrorInsightDetail
			if err := json.Unmarshal([]byte(detail), &row); err != nil {
				return nil, err
			}
			out.Details = append(out.Details, row)
		case "tails":
			out.Tails = append(out.Tails, bucket)
		case "types":
			out.Types = append(out.Types, bucket)
			out.Total += bucket.Count
		case "accounts":
			out.Accounts = append(out.Accounts, bucket)
		case "groups":
			out.Groups = append(out.Groups, bucket)
		case "models":
			out.Models = append(out.Models, bucket)
		}
	}
	return out, rows.Err()
}
