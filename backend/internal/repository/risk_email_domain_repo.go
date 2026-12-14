package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// 垃圾邮箱域库的仓储实现（与 risk_ip_repo.go 同构）。
//
// 之所以和 IP 库放在同一个仓储（userRepository）上：两者的证据来源都是 users 表，
// 且都要在「禁用用户」这一条链路上同时落库；拆成两个仓储只会多一次连线。

// GetRiskEmailDomain 按域精确读取一条记录。命中主键索引，注册路径每次一次查询。
func (r *userRepository) GetRiskEmailDomain(ctx context.Context, domain string) (*service.RiskEmailDomainEntry, error) {
	rows, err := r.sql.QueryContext(ctx, `
		SELECT domain, status, reason, source, evidence_users, hit_count, note
		FROM risk_email_domains WHERE domain = $1`, domain)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, rows.Err()
	}
	entry := &service.RiskEmailDomainEntry{}
	if err := rows.Scan(&entry.Domain, &entry.Status, &entry.Reason, &entry.Source,
		&entry.EvidenceUsers, &entry.HitCount, &entry.Note); err != nil {
		return nil, err
	}
	return entry, rows.Err()
}

// UpsertRiskEmailDomains 批量把域写入库。
// 已存在的域只刷新 last_seen_at：入库是自动动作，不能把管理员手工放行的域改回拦截。
func (r *userRepository) UpsertRiskEmailDomains(ctx context.Context, entries []service.RiskEmailDomainUpsert) error {
	if len(entries) == 0 {
		return nil
	}
	domains := make([]string, 0, len(entries))
	reasons := make([]string, 0, len(entries))
	sources := make([]string, 0, len(entries))
	for _, entry := range entries {
		domains = append(domains, entry.Domain)
		reasons = append(reasons, entry.Reason)
		sources = append(sources, entry.Source)
	}

	_, err := r.sql.ExecContext(ctx, `
		INSERT INTO risk_email_domains (domain, reason, source, evidence_users, last_seen_at)
		SELECT unnest($1::text[]), unnest($2::text[]), unnest($3::text[]), 1, NOW()
		ON CONFLICT (domain) DO UPDATE
		SET last_seen_at = NOW(), updated_at = NOW()`,
		pq.Array(domains), pq.Array(reasons), pq.Array(sources))
	return err
}

// AddRiskEmailDomainUserLinks 批量登记「域 × 用户」证据。
// 主键 (domain, user_id) + ON CONFLICT DO NOTHING 保证同一用户重复禁用不会重复计数。
func (r *userRepository) AddRiskEmailDomainUserLinks(ctx context.Context, domains []string, userID int64, reason, source string) error {
	if len(domains) == 0 {
		return nil
	}
	reasons := make([]string, len(domains))
	sources := make([]string, len(domains))
	for i := range domains {
		reasons[i] = reason
		sources[i] = source
	}
	_, err := r.sql.ExecContext(ctx, `
		INSERT INTO risk_email_domain_user_links (domain, user_id, reason, source)
		SELECT unnest($1::text[]), $2, unnest($3::text[]), unnest($4::text[])
		ON CONFLICT DO NOTHING`,
		pq.Array(domains), userID, pq.Array(reasons), pq.Array(sources))
	return err
}

// RefreshRiskEmailDomainEvidence 用证据表反算 evidence_users，只更新本次涉及的域。
func (r *userRepository) RefreshRiskEmailDomainEvidence(ctx context.Context, domains []string) error {
	if len(domains) == 0 {
		return nil
	}
	_, err := r.sql.ExecContext(ctx, `
		UPDATE risk_email_domains d
		SET evidence_users = l.cnt, updated_at = NOW()
		FROM (
			SELECT domain, count(*) AS cnt
			FROM risk_email_domain_user_links
			WHERE domain = ANY($1::text[])
			GROUP BY domain
		) l
		WHERE d.domain = l.domain`,
		pq.Array(domains))
	return err
}

// IncrementRiskEmailDomainHit 记录一次注册拦截命中。
func (r *userRepository) IncrementRiskEmailDomainHit(ctx context.Context, domain string) error {
	_, err := r.sql.ExecContext(ctx, `
		UPDATE risk_email_domains
		SET hit_count = hit_count + 1, last_hit_at = NOW(), updated_at = NOW()
		WHERE domain = $1`, domain)
	return err
}

// ListRiskEmailDomains 管理端分页查询。
func (r *userRepository) ListRiskEmailDomains(ctx context.Context, filter service.RiskEmailDomainFilter) ([]service.RiskEmailDomainEntry, int, error) {
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 3)
	if filter.Status != "" {
		args = append(args, filter.Status)
		conditions = append(conditions, fmt.Sprintf("status = $%d", len(args)))
	}
	if query := strings.TrimSpace(filter.Query); query != "" {
		args = append(args, "%"+query+"%")
		conditions = append(conditions, fmt.Sprintf("(domain ILIKE $%d OR reason ILIKE $%d OR note ILIKE $%d)",
			len(args), len(args), len(args)))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	var total int
	countRows, err := r.sql.QueryContext(ctx, "SELECT count(*) FROM risk_email_domains"+where, args...)
	if err != nil {
		return nil, 0, err
	}
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			countRows.Close()
			return nil, 0, err
		}
	}
	countRows.Close()
	if err := countRows.Err(); err != nil {
		return nil, 0, err
	}

	limit := filter.PageSize
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := (filter.Page - 1) * limit
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)

	rows, err := r.sql.QueryContext(ctx, fmt.Sprintf(`
		SELECT domain, status, reason, source, evidence_users, hit_count, note, created_at, last_hit_at
		FROM risk_email_domains%s
		ORDER BY updated_at DESC
		LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	entries := make([]service.RiskEmailDomainEntry, 0, limit)
	for rows.Next() {
		entry := service.RiskEmailDomainEntry{}
		if err := rows.Scan(&entry.Domain, &entry.Status, &entry.Reason, &entry.Source,
			&entry.EvidenceUsers, &entry.HitCount, &entry.Note, &entry.CreatedAt, &entry.LastHitAt); err != nil {
			return nil, 0, err
		}
		entries = append(entries, entry)
	}
	return entries, total, rows.Err()
}

// UpdateRiskEmailDomainStatus 人工封禁 / 放行。
func (r *userRepository) UpdateRiskEmailDomainStatus(ctx context.Context, domain, status, note string) error {
	_, err := r.sql.ExecContext(ctx, `
		UPDATE risk_email_domains
		SET status = $2, note = $3, updated_at = NOW()
		WHERE domain = $1`, domain, status, note)
	return err
}

// GetUserEmail 读取单个用户的邮箱（入库时据此取域）。
func (r *userRepository) GetUserEmail(ctx context.Context, userID int64) (string, error) {
	rows, err := r.sql.QueryContext(ctx, `SELECT email FROM users WHERE id = $1 AND deleted_at IS NULL`, userID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", rows.Err()
	}
	var email string
	if err := rows.Scan(&email); err != nil {
		return "", err
	}
	return email, rows.Err()
}

// ListRiskEmailDomainBackfillUserIDs 列出待回溯入库的用户。
// 范围比 IP 库宽：除了禁用账号，还包括被判 suspect 但仍是 active 的账号——
// 线上实证里这批人领完赠金余额只剩 0.03，禁用动作往往来不及，
// 但「这个域注册出过风险账号」已经是可用的结论。
// 只返回还没贡献过域证据的用户，可重复调用。
func (r *userRepository) ListRiskEmailDomainBackfillUserIDs(ctx context.Context, limit int) ([]int64, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT u.id FROM users u
		WHERE (u.status = 'disabled' OR u.risk_level IN ('suspect', 'abnormal', 'ip_suspect'))
		  AND u.email <> ''
		  AND u.deleted_at IS NULL
		  AND NOT EXISTS (
		      SELECT 1 FROM risk_email_domain_user_links l WHERE l.user_id = u.id
		  )
		ORDER BY u.id
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := make([]int64, 0, limit)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// IncrementRiskIPAttempt 累计一个 IP 的注册失败次数并返回累计值。
//
// 24 小时滚动：距上次失败超过 24 小时就把计数重置为 1，避免一个正常用户
// 半年里手滑 5 次就被永久拉黑。返回的计数由服务层决定是否入库。
func (r *userRepository) IncrementRiskIPAttempt(ctx context.Context, ip, reason string) (int, error) {
	rows, err := r.sql.QueryContext(ctx, `
		INSERT INTO risk_ip_blacklist (ip_address, reason, source, evidence_users, attempt_count, last_seen_at)
		VALUES ($1, $2, 'registration_reject', 0, 1, NOW())
		ON CONFLICT (ip_address) DO UPDATE
		SET attempt_count = CASE
				WHEN risk_ip_blacklist.last_seen_at < NOW() - INTERVAL '24 hours' THEN 1
				ELSE risk_ip_blacklist.attempt_count + 1
			END,
			reason = CASE
				WHEN risk_ip_blacklist.reason = '' THEN EXCLUDED.reason
				ELSE risk_ip_blacklist.reason
			END,
			last_seen_at = NOW(), updated_at = NOW()
		RETURNING attempt_count`, ip, reason)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}
