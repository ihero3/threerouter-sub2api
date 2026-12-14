package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

var _ service.IPReputationRepository = (*userRepository)(nil)

// ProvideIPReputationRepository 把通用用户仓储收窄成 IP 库仓储。
// userRepository 必然实现该接口（见上方编译期断言）；这里用安全断言，
// 将来换实现也不会在启动期 panic，只是 IP 库风控自动降级为关闭。
func ProvideIPReputationRepository(repo service.UserRepository) service.IPReputationRepository {
	r, _ := repo.(service.IPReputationRepository)
	return r
}

// CollectUserNetworkIPs 汇总一个用户在网络侧留下的全部 IP：
//   1) users.register_ip —— 注册时的出口 IP（最持久，日志清理后仍然保留）
//   2) usage_logs.ip_address —— 调用模型时的客户端 IP
//   3) registration_device_fingerprints.register_ip —— 注册指纹流水里的 IP
//
// 用 UNION 而不是三次查询再合并：数据库内去重，只回传一次。
// usage_logs 走 idx_usage_logs_user_created_desc，单用户维度不是全表扫描。
func (r *userRepository) CollectUserNetworkIPs(ctx context.Context, userID int64) ([]string, error) {
	rows, err := r.sql.QueryContext(ctx, `
		SELECT DISTINCT ip FROM (
			SELECT register_ip AS ip FROM users WHERE id = $1 AND register_ip <> ''
			UNION
			SELECT ip_address AS ip FROM usage_logs
			 WHERE user_id = $1 AND ip_address IS NOT NULL AND ip_address <> ''
			UNION
			SELECT register_ip AS ip FROM registration_device_fingerprints
			 WHERE user_id = $1 AND register_ip <> ''
		) t`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ips := make([]string, 0, 8)
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}
		ips = append(ips, ip)
	}
	return ips, rows.Err()
}

// UpsertRiskIPBlacklist 批量把 IP 写入垃圾 IP 库。
// 已存在的 IP 只刷新 last_seen_at，不覆盖人工改过的 status/note：
// 入库是自动动作，不能把管理员手工放行的 IP 又改回拦截。
func (r *userRepository) UpsertRiskIPBlacklist(ctx context.Context, entries []service.RiskIPUpsert) error {
	if len(entries) == 0 {
		return nil
	}
	ips := make([]string, 0, len(entries))
	reasons := make([]string, 0, len(entries))
	sources := make([]string, 0, len(entries))
	for _, entry := range entries {
		ips = append(ips, entry.IP)
		reasons = append(reasons, entry.Reason)
		sources = append(sources, entry.Source)
	}

	_, err := r.sql.ExecContext(ctx, `
		INSERT INTO risk_ip_blacklist (ip_address, reason, source, evidence_users, last_seen_at)
		SELECT unnest($1::text[]), unnest($2::text[]), unnest($3::text[]), 1, NOW()
		ON CONFLICT (ip_address) DO UPDATE
		SET last_seen_at = NOW(), updated_at = NOW()`,
		pq.Array(ips), pq.Array(reasons), pq.Array(sources))
	return err
}

// AddRiskIPUserLinks 批量登记「IP × 用户」证据。
// 主键 (ip_address, user_id) + ON CONFLICT DO NOTHING 保证同一用户重复禁用不会重复计数。
func (r *userRepository) AddRiskIPUserLinks(ctx context.Context, ips []string, userID int64, reason, source string) error {
	if len(ips) == 0 {
		return nil
	}
	reasons := make([]string, len(ips))
	sources := make([]string, len(ips))
	for i := range ips {
		reasons[i] = reason
		sources[i] = source
	}
	_, err := r.sql.ExecContext(ctx, `
		INSERT INTO risk_ip_user_links (ip_address, user_id, reason, source)
		SELECT unnest($1::text[]), $2, unnest($3::text[]), unnest($4::text[])
		ON CONFLICT DO NOTHING`,
		pq.Array(ips), userID, pq.Array(reasons), pq.Array(sources))
	return err
}

// RefreshRiskIPEvidenceCount 用证据表反算 evidence_users，保证数值精确且可重入。
// 只更新本次涉及的 IP，不做全表重算。
func (r *userRepository) RefreshRiskIPEvidenceCount(ctx context.Context, ips []string) error {
	if len(ips) == 0 {
		return nil
	}
	_, err := r.sql.ExecContext(ctx, `
		UPDATE risk_ip_blacklist b
		SET evidence_users = l.cnt, updated_at = NOW()
		FROM (
			SELECT ip_address, count(*) AS cnt
			FROM risk_ip_user_links
			WHERE ip_address = ANY($1::text[])
			GROUP BY ip_address
		) l
		WHERE b.ip_address = l.ip_address`,
		pq.Array(ips))
	return err
}

// GetRiskIPBlacklist 按 IP 精确读取一条记录。命中主键索引，注册路径每次一次查询。
func (r *userRepository) GetRiskIPBlacklist(ctx context.Context, ip string) (*service.RiskIPBlacklistEntry, error) {
	rows, err := r.sql.QueryContext(ctx, `
		SELECT ip_address, status, reason, source, evidence_users, hit_count, attempt_count, note
		FROM risk_ip_blacklist WHERE ip_address = $1`, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, rows.Err()
	}
	entry := &service.RiskIPBlacklistEntry{}
	if err := rows.Scan(&entry.IP, &entry.Status, &entry.Reason, &entry.Source,
		&entry.EvidenceUsers, &entry.HitCount, &entry.AttemptCount, &entry.Note); err != nil {
		return nil, err
	}
	return entry, rows.Err()
}

// IncrementRiskIPHit 记录一次注册拦截命中，用于识别持续对抗的 IP。
func (r *userRepository) IncrementRiskIPHit(ctx context.Context, ip string) error {
	_, err := r.sql.ExecContext(ctx, `
		UPDATE risk_ip_blacklist
		SET hit_count = hit_count + 1, last_hit_at = NOW(), updated_at = NOW()
		WHERE ip_address = $1`, ip)
	return err
}

// ListRiskIPBlacklist 管理端分页查询。
// filter 为空时返回全部；status 只接受 active/released（由服务层收敛）。
func (r *userRepository) ListRiskIPBlacklist(ctx context.Context, filter service.RiskIPListFilter) ([]service.RiskIPBlacklistEntry, int, error) {
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 3)
	if filter.Status != "" {
		args = append(args, filter.Status)
		conditions = append(conditions, fmt.Sprintf("status = $%d", len(args)))
	}
	if query := strings.TrimSpace(filter.Query); query != "" {
		args = append(args, "%"+query+"%")
		conditions = append(conditions, fmt.Sprintf("(ip_address ILIKE $%d OR reason ILIKE $%d OR note ILIKE $%d)",
			len(args), len(args), len(args)))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	var total int
	countRows, err := r.sql.QueryContext(ctx, "SELECT count(*) FROM risk_ip_blacklist"+where, args...)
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
		SELECT ip_address, status, reason, source, evidence_users, hit_count, attempt_count, note, created_at, last_hit_at
		FROM risk_ip_blacklist%s
		ORDER BY updated_at DESC
		LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	entries := make([]service.RiskIPBlacklistEntry, 0, limit)
	for rows.Next() {
		entry := service.RiskIPBlacklistEntry{}
		if err := rows.Scan(&entry.IP, &entry.Status, &entry.Reason, &entry.Source,
			&entry.EvidenceUsers, &entry.HitCount, &entry.AttemptCount, &entry.Note, &entry.CreatedAt, &entry.LastHitAt); err != nil {
			return nil, 0, err
		}
		entries = append(entries, entry)
	}
	return entries, total, rows.Err()
}

// UpdateRiskIPBlacklistStatus 人工封禁/解封。
func (r *userRepository) UpdateRiskIPBlacklistStatus(ctx context.Context, ip, status, note string) error {
	_, err := r.sql.ExecContext(ctx, `
		UPDATE risk_ip_blacklist
		SET status = $2, note = $3, updated_at = NOW()
		WHERE ip_address = $1`, ip, status, note)
	return err
}

// ListRiskIPBackfillTargets 列出待回溯入库的用户，并给出各自应记录的入库原因。
//
// 范围比「仅禁用账号」宽：status=disabled 之外，还包括 risk_level ∈ {suspect, abnormal}
// 的账号——suspect 在人工复核前仍是 active，但风控已经判定它可疑，它用过的 IP
// 属于可沉淀的注册拦截信号（线上 1571 个 suspect+active 曾经一个 IP 都没入库）。
// ip_suspect 是已废弃的轻标记（账号照常可用，误伤率高），刻意不纳入。
// 只返回还没有贡献过 IP 证据的用户，可重复调用。
func (r *userRepository) ListRiskIPBackfillTargets(ctx context.Context, limit int) ([]service.RiskIPBackfillTarget, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := r.sql.QueryContext(ctx, `
		SELECT u.id,
		       CASE WHEN u.status = 'disabled' THEN 'disabled_user' ELSE 'risk_user' END AS reason
		FROM users u
		WHERE (u.status = 'disabled' OR u.risk_level IN ('suspect', 'abnormal'))
		  AND u.deleted_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM risk_ip_user_links l WHERE l.user_id = u.id)
		ORDER BY u.id
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	targets := make([]service.RiskIPBackfillTarget, 0, limit)
	for rows.Next() {
		var target service.RiskIPBackfillTarget
		if err := rows.Scan(&target.UserID, &target.Reason); err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, rows.Err()
}
