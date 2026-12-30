package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/ent/authidentity"
	"github.com/Wei-Shaw/sub2api/ent/authidentitychannel"
	dbgroup "github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/ent/identityadoptiondecision"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
	dbuser "github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/ent/userallowedgroup"
	"github.com/Wei-Shaw/sub2api/ent/usersubscription"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"

	entsql "entgo.io/ent/dialect/sql"
)

type userRepository struct {
	client *dbent.Client
	sql    sqlExecutor
	// maxBalanceOverdraft 余额透支硬下限（billing.max_balance_overdraft）；>0 生效。
	// wire_gen.go 手工注入；未注入时为 0（DeductBalance 沿用无下限旧行为）。
	maxBalanceOverdraft float64
	// mediaPaidQuotaConfig 媒体实付额度倍数与生效时间读取器（wire_gen.go 手工注入）。
	// 未注入时回退默认（倍数 1、不做时间过滤），保持既有行为。
	mediaPaidQuotaConfig func(context.Context) service.MediaPaidQuotaConfig

	// sharedIPsCache 缓存近 10 天共享 IP 聚合结果（管理端用户列表每次都会查）。
	// 该聚合跨全表 usage_logs，短 TTL 足以吸收列表翻页/刷新的重复查询，同时
	// 保证风控打标在数十秒内跟上新数据。
	sharedIPsMu       sync.Mutex
	sharedIPsCache    map[string]bool
	sharedIPsCachedAt time.Time
}

var _ service.RedeemUserAdjustmentRepository = (*userRepository)(nil)
var _ service.RegistrationIPQuotaRepository = (*userRepository)(nil)
var _ service.RegistrationIPWindowCounter = (*userRepository)(nil)
var _ service.RegistrationIPPrefixRepository = (*userRepository)(nil)
var _ service.RegistrationRiskSnapshotRepository = (*userRepository)(nil)
var _ service.RiskExemptionBatchRepository = (*userRepository)(nil)
var _ service.UserRiskReviewRepository = (*userRepository)(nil)
var _ service.UserReviewMarkRepository = (*userRepository)(nil)
var _ service.IPPenaltyRefundRepository = (*userRepository)(nil)

func NewUserRepository(client *dbent.Client, sqlDB *sql.DB) service.UserRepository {
	return newUserRepositoryWithSQL(client, sqlDB)
}

func newUserRepositoryWithSQL(client *dbent.Client, sqlq sqlExecutor) *userRepository {
	return &userRepository{client: client, sql: sqlq}
}

// SetMediaPaidQuotaConfigProvider 注入媒体实付额度的倍数与生效时间读取器。
func (r *userRepository) SetMediaPaidQuotaConfigProvider(fn func(context.Context) service.MediaPaidQuotaConfig) {
	if r == nil {
		return
	}
	r.mediaPaidQuotaConfig = fn
}

func (r *userRepository) quotaConfig(ctx context.Context) service.MediaPaidQuotaConfig {
	if r == nil || r.mediaPaidQuotaConfig == nil {
		return service.DefaultMediaPaidQuotaConfig()
	}
	return r.mediaPaidQuotaConfig(ctx)
}

func (r *userRepository) Create(ctx context.Context, userIn *service.User) error {
	return r.create(ctx, userIn, false, "", 0, nil, "", 0, time.Time{}, 0, time.Time{})
}

// CreateWithEmailAliasGuard 见 service.UserRepository：在邮箱唯一性锁内复查收件箱身份，
// 供注册路径使用。
func (r *userRepository) CreateWithEmailAliasGuard(ctx context.Context, userIn *service.User) error {
	return r.create(ctx, userIn, true, "", 0, nil, "", 0, time.Time{}, 0, time.Time{})
}

// CountUsersByEmailDomain 统计指定可注册主域名及其子域名下的未删除用户。
// since 非 nil 时只统计该时刻之后注册的用户（每日配额窗口）。
func (r *userRepository) CountUsersByEmailDomain(ctx context.Context, domain string, since *time.Time) (int, error) {
	return countUsersByEmailDomainWithClient(ctx, clientFromContext(ctx, r.client), domain, since)
}

// CountUsersByRegisterIP 统计同一注册 IP 在 since 之后创建的未删除用户（每日配额窗口）。
func (r *userRepository) CountUsersByRegisterIP(ctx context.Context, ip string, since time.Time) (int, error) {
	return countUsersByRegisterIPWithClient(ctx, clientFromContext(ctx, r.client), ip, since)
}

// countUsersByRegisterIPWindowsSQL 一条条件聚合同时算出小时窗口与配额窗口的注册数。
// $1 注册 IP；$2 小时窗口起点；$3 较长窗口起点（须不晚于 $2）。
// 谓词与 countUsersByRegisterIPWithClient 保持一致（含 register_ip 非空，以命中部分索引）。
const countUsersByRegisterIPWindowsSQL = `
SELECT
    COUNT(*) FILTER (WHERE created_at >= $2) AS hourly_count,
    COUNT(*) AS quota_count
FROM users
WHERE register_ip = $1
  AND register_ip <> ''
  AND deleted_at IS NULL
  AND created_at >= $3
`

// CountUsersByRegisterIPWindows 一次查询同时返回同一 IP 在小时窗口与配额窗口内的注册数，
// 供注册入口把「小时限流」和「6 小时配额」合并为一次数据库往返。
// 并发兜底仍由建号事务内的 CreateWithRegistrationGuards 复查完成。
func (r *userRepository) CountUsersByRegisterIPWindows(ctx context.Context, ip string, hourlySince, quotaSince time.Time) (int, int, error) {
	if r.sql == nil {
		return 0, 0, fmt.Errorf("sql executor is not configured")
	}
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return 0, 0, nil
	}
	if quotaSince.After(hourlySince) {
		quotaSince = hourlySince
	}
	rows, err := r.sql.QueryContext(ctx, countUsersByRegisterIPWindowsSQL, ip, hourlySince, quotaSince)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, 0, err
		}
		return 0, 0, nil
	}
	var hourly, quota int
	if err := rows.Scan(&hourly, &quota); err != nil {
		return 0, 0, err
	}
	return hourly, quota, rows.Err()
}

// ListUserIDsByRegisterIP 返回同一注册 IP 在 since 之后创建的未删除用户 ID 列表。
// 供注册 IP 关联规则的回溯补打标使用（查询条件与 CountUsersByRegisterIP 完全一致，
// 包括部分索引所需的 RegisterIPNEQ("") 谓词）。
func (r *userRepository) ListUserIDsByRegisterIP(ctx context.Context, ip string, since time.Time) ([]int64, error) {
	client := clientFromContext(ctx, r.client)
	ip = strings.TrimSpace(ip)
	if client == nil || ip == "" {
		return nil, nil
	}
	query := client.User.Query().Where(dbuser.RegisterIPEQ(ip), dbuser.RegisterIPNEQ(""))
	if !since.IsZero() {
		query = query.Where(dbuser.CreatedAtGTE(since))
	}
	return query.IDs(ctx)
}

// 谓词必须与迁移 288 的表达式索引逐字一致（split_part 等值），否则索引失效退化为全表扫描。
// register_ip LIKE '209.50.1.%' 用裸列，命中不了 (split_part(...)||...) 表达式索引；
// 参数化 LIKE 在 PostgreSQL generic plan 下还可能不走索引，故一律用等值表达式。
// 部分索引条件 `register_ip <> ” AND register_ip NOT LIKE '%:%'` 已由 WHERE 覆盖。
const countUsersByRegisterIPPrefix24SQL = `
SELECT COUNT(*) FROM users
WHERE register_ip <> ''
  AND register_ip NOT LIKE '%:%'
  AND (split_part(register_ip, '.', 1) || '.' || split_part(register_ip, '.', 2) || '.' || split_part(register_ip, '.', 3)) = $1
  AND deleted_at IS NULL
  AND created_at >= $2
`

const countUsersByRegisterIPPrefix16SQL = `
SELECT COUNT(*) FROM users
WHERE register_ip <> ''
  AND register_ip NOT LIKE '%:%'
  AND (split_part(register_ip, '.', 1) || '.' || split_part(register_ip, '.', 2)) = $1
  AND deleted_at IS NULL
  AND created_at >= $2
`

// CountUsersByRegisterIPPrefix 统计同一 IPv4 网段在 since 之后创建的未删除用户。
// prefix 由 service.RegistrationIPPrefix 生成 CIDR；按掩码位数选用对应的表达式索引。
func (r *userRepository) CountUsersByRegisterIPPrefix(ctx context.Context, prefix string, since time.Time) (int, error) {
	value, bits := service.RegistrationIPPrefixExpression(prefix)
	query := countUsersByRegisterIPPrefix24SQL
	if bits == 16 {
		query = countUsersByRegisterIPPrefix16SQL
	}
	if r.sql == nil || value == "" {
		return 0, nil
	}
	rows, err := r.sql.QueryContext(ctx, query, value, since)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, nil
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}

// 与 count 侧同理：谓词必须与迁移 288 表达式索引一致，避免团伙回溯全表扫描。
const listUserIDsByRegisterIPPrefix24SQL = `
SELECT id FROM users
WHERE register_ip <> ''
  AND register_ip NOT LIKE '%:%'
  AND (split_part(register_ip, '.', 1) || '.' || split_part(register_ip, '.', 2) || '.' || split_part(register_ip, '.', 3)) = $1
  AND deleted_at IS NULL
  AND created_at >= $2
ORDER BY id
`

const listUserIDsByRegisterIPPrefix16SQL = `
SELECT id FROM users
WHERE register_ip <> ''
  AND register_ip NOT LIKE '%:%'
  AND (split_part(register_ip, '.', 1) || '.' || split_part(register_ip, '.', 2)) = $1
  AND deleted_at IS NULL
  AND created_at >= $2
ORDER BY id
`

// ListUserIDsByRegisterIPPrefix 返回同一 IPv4 网段在 since 之后关联的用户 ID。
func (r *userRepository) ListUserIDsByRegisterIPPrefix(ctx context.Context, prefix string, since time.Time) ([]int64, error) {
	value, bits := service.RegistrationIPPrefixExpression(prefix)
	query := listUserIDsByRegisterIPPrefix24SQL
	if bits == 16 {
		query = listUserIDsByRegisterIPPrefix16SQL
	}
	if r.sql == nil || value == "" {
		return nil, nil
	}
	rows, err := r.sql.QueryContext(ctx, query, value, since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

const createRegistrationRiskSnapshotSQL = `
INSERT INTO registration_risk_snapshots (
    user_id, email_domain, register_ip, prefix24, prefix16, asn,
    ua_hash, device_signal_hash, captcha_ref, risk_score
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
ON CONFLICT (user_id) DO UPDATE SET
    email_domain = EXCLUDED.email_domain,
    register_ip = EXCLUDED.register_ip,
    prefix24 = EXCLUDED.prefix24,
    prefix16 = EXCLUDED.prefix16,
    asn = EXCLUDED.asn,
    ua_hash = EXCLUDED.ua_hash,
    device_signal_hash = EXCLUDED.device_signal_hash,
    captcha_ref = EXCLUDED.captcha_ref,
    risk_score = EXCLUDED.risk_score
`

// CreateRegistrationRiskSnapshot 写入或刷新注册风险快照。
func (r *userRepository) CreateRegistrationRiskSnapshot(ctx context.Context, snapshot *service.RegistrationRiskSnapshot) error {
	if r.sql == nil || snapshot == nil || snapshot.UserID <= 0 {
		return nil
	}
	_, err := r.sql.ExecContext(ctx, createRegistrationRiskSnapshotSQL,
		snapshot.UserID, snapshot.EmailDomain, snapshot.RegisterIP, snapshot.Prefix24,
		snapshot.Prefix16, snapshot.ASN, snapshot.UserAgentHash, snapshot.DeviceSignalHash,
		snapshot.CaptchaRef, snapshot.RiskScore)
	return err
}

const getRegistrationRiskSnapshotSQL = `
SELECT user_id, email_domain, register_ip, prefix24, prefix16, asn,
       ua_hash, device_signal_hash, captcha_ref, risk_score, created_at
FROM registration_risk_snapshots
WHERE user_id = $1
`

// GetRegistrationRiskSnapshot 读取注册风险快照；未找到时返回 (nil, nil)。
func (r *userRepository) GetRegistrationRiskSnapshot(ctx context.Context, userID int64) (*service.RegistrationRiskSnapshot, error) {
	if r.sql == nil || userID <= 0 {
		return nil, nil
	}
	rows, err := r.sql.QueryContext(ctx, getRegistrationRiskSnapshotSQL, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if errors.Is(rows.Err(), sql.ErrNoRows) {
			return nil, nil
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, nil
	}
	var snapshot service.RegistrationRiskSnapshot
	if err := rows.Scan(
		&snapshot.UserID, &snapshot.EmailDomain, &snapshot.RegisterIP, &snapshot.Prefix24,
		&snapshot.Prefix16, &snapshot.ASN, &snapshot.UserAgentHash, &snapshot.DeviceSignalHash,
		&snapshot.CaptchaRef, &snapshot.RiskScore, &snapshot.CreatedAt); err != nil {
		return nil, err
	}
	return &snapshot, rows.Err()
}

// CreateWithEmailAliasGuardAndDomainLimit 串行化非白名单域名的注册请求，
// 并在用户写入的同一事务内复查域名额度。
func (r *userRepository) CreateWithEmailAliasGuardAndDomainLimit(ctx context.Context, userIn *service.User, domain string, limit int, since *time.Time) error {
	return r.create(ctx, userIn, true, normalizeEmailDomain(domain), limit, since, "", 0, time.Time{}, 0, time.Time{})
}

// CreateWithRegistrationGuards 在同一事务内复查域名配额与「同一 IP 注册数」配额（每日档 + 30 天档）。
// IP 配额按 IP 加锁串行化，避免并发注册同时通过预检后各自建号。
func (r *userRepository) CreateWithRegistrationGuards(ctx context.Context, userIn *service.User, guard service.RegistrationCreateGuard) error {
	return r.create(ctx, userIn, true, guard.EmailDomain, guard.EmailDomainLimit, guard.EmailDomainSince,
		guard.RegisterIP, guard.RegisterIPLimit, guard.RegisterIPSince,
		guard.RegisterIPMonthlyLimit, guard.RegisterIPMonthlySince)
}

func (r *userRepository) create(ctx context.Context, userIn *service.User, guardEmailAlias bool, domainLimit string, domainLimitN int, domainLimitSince *time.Time, registerIP string, registerIPLimit int, registerIPSince time.Time, registerIPMonthlyLimit int, registerIPMonthlySince time.Time) error {
	if userIn == nil {
		return nil
	}

	// 统一使用 ent 的事务：保证用户与允许分组的更新原子化，
	// 并避免基于 *sql.Tx 手动构造 ent client 导致的 ExecQuerier 断言错误。
	//
	// 注意：ent 的 Client.Tx 不感知上下文中的事务（只检查 driver 类型），
	// 因此必须显式检查 TxFromContext：当调用方已开启外部事务（如注册时的
	// “建用户 + 占用邀请码”原子事务），直接复用其 client，由调用方统一提交/回滚，
	// 否则用户写入会落入独立事务并自行提交，导致外层事务无法回滚（孤儿用户）。
	var txClient *dbent.Client
	txCtx := ctx
	var ownedTx *dbent.Tx
	if existingTx := dbent.TxFromContext(ctx); existingTx != nil {
		txClient = existingTx.Client()
	} else {
		tx, err := r.client.Tx(ctx)
		switch {
		case errors.Is(err, dbent.ErrTxStarted):
			// r.client 本身已是事务绑定 client（client 注入式事务，如集成测试
			// 夹具 tx.Client()）：直接复用，提交/回滚由 client 的持有方负责。
			txClient = r.client
		case err != nil:
			return err
		default:
			ownedTx = tx
			defer func() { _ = ownedTx.Rollback() }()
			txClient = tx.Client()
			txCtx = dbent.NewTxContext(ctx, tx)
		}
	}

	lockKeys := []string{normalizedEmailUniquenessLockKey(userIn.Email)}
	if guardEmailAlias {
		// 别名变体的字面量不同，唯一索引无法兜底；用收件箱身份锁把同一收件箱的并发注册串行化。
		lockKeys = append(lockKeys, emailAliasUniquenessLockKey(userIn.Email))
	}
	if domainLimit != "" {
		lockKeys = append(lockKeys, registrationEmailDomainLockKey(domainLimit))
	}
	if (registerIPLimit > 0 || registerIPMonthlyLimit > 0) && strings.TrimSpace(registerIP) != "" {
		lockKeys = append(lockKeys, registrationIPLockKey(registerIP))
	}
	releaseEmailLock, err := lockRepositoryScopedKeys(
		txCtx,
		txClient,
		txAwareSQLExecutor(txCtx, r.sql, r.client),
		lockKeys...,
	)
	if err != nil {
		return err
	}
	defer releaseEmailLock()

	if domainLimit != "" {
		count, err := countUsersByEmailDomainWithClient(txCtx, txClient, domainLimit, domainLimitSince)
		if err != nil {
			return err
		}
		if domainLimitN < service.RegistrationEmailDomainQuotaLimitMin {
			domainLimitN = service.RegistrationEmailDomainQuotaLimitDefault
		}
		if count >= domainLimitN {
			// 与预检保持同一 reason，errors.Is 判定不受影响；窗口由 since 推导，
			// 保证并发挤掉配额时用户看到的文案与预检一致。
			window := service.RegistrationEmailDomainQuotaWindowTotal
			if domainLimitSince != nil {
				window = service.RegistrationEmailDomainQuotaWindowDaily
			}
			return service.BuildEmailDomainRegistrationLimitError(domainLimitN, window)
		}
	}

	if registerIPLimit > 0 && strings.TrimSpace(registerIP) != "" {
		count, err := countUsersByRegisterIPWithClient(txCtx, txClient, registerIP, registerIPSince)
		if err != nil {
			return err
		}
		if count >= registerIPLimit {
			// 与预检保持同一 reason，并发挤掉配额时用户看到的文案与预检一致。
			return service.BuildRegistrationIPLimitError(registerIPLimit)
		}
	}
	if registerIPMonthlyLimit > 0 && strings.TrimSpace(registerIP) != "" {
		count, err := countUsersByRegisterIPWithClient(txCtx, txClient, registerIP, registerIPMonthlySince)
		if err != nil {
			return err
		}
		if count >= registerIPMonthlyLimit {
			return service.BuildRegistrationIPMonthlyLimitError(registerIPMonthlyLimit)
		}
	}

	if err := ensureNormalizedEmailAvailableWithClient(txCtx, txClient, 0, userIn.Email); err != nil {
		return err
	}

	if guardEmailAlias {
		aliasExists, err := existsByEmailAliasWithClient(txCtx, txClient, userIn.Email)
		if err != nil {
			return err
		}
		if aliasExists {
			return service.ErrEmailExists
		}
	}

	created, err := txClient.User.Create().
		SetEmail(userIn.Email).
		SetUsername(userIn.Username).
		SetNotes(userIn.Notes).
		SetPasswordHash(userIn.PasswordHash).
		SetRole(userIn.Role).
		SetBalance(userIn.Balance).
		SetConcurrency(userIn.Concurrency).
		SetStatus(userIn.Status).
		SetSignupSource(userSignupSourceOrDefault(userIn.SignupSource)).
		SetNillableLastLoginAt(userIn.LastLoginAt).
		SetNillableLastActiveAt(userIn.LastActiveAt).
		SetRpmLimit(userIn.RPMLimit).
		SetRestrictPublicGroups(userIn.RestrictPublicGroups).
		SetRegisterIP(userIn.RegisterIP).
		SetRegisterCountry(userIn.RegisterCountry).
		Save(txCtx)
	if err != nil {
		return translatePersistenceError(err, nil, service.ErrEmailExists)
	}

	if err := r.syncUserAllowedGroupsWithClient(txCtx, txClient, created.ID, userIn.AllowedGroups); err != nil {
		return err
	}
	if err := ensureEmailAuthIdentityWithClient(txCtx, txClient, created.ID, created.Email, "user_repo_create"); err != nil {
		return err
	}

	if ownedTx != nil {
		if err := ownedTx.Commit(); err != nil {
			return err
		}
	}

	applyUserEntityToService(userIn, created)
	return nil
}

func (r *userRepository) GetByID(ctx context.Context, id int64) (*service.User, error) {
	m, err := r.client.User.Query().Where(dbuser.IDEQ(id)).Only(ctx)
	if err != nil {
		return nil, translatePersistenceError(err, service.ErrUserNotFound, nil)
	}

	out := userEntityToService(m)
	groups, err := r.loadAllowedGroups(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	if v, ok := groups[id]; ok {
		out.AllowedGroups = v
	}
	reviewed, err := r.loadReviewedAtByUserIDs(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	if reviewedAt, ok := reviewed[id]; ok {
		out.ReviewedAt = &reviewedAt
	}
	return out, nil
}

func (r *userRepository) GetByIDIncludeDeleted(ctx context.Context, id int64) (*service.User, error) {
	ctx = mixins.SkipSoftDelete(ctx)
	m, err := r.client.User.Query().Where(dbuser.IDEQ(id)).Only(ctx)
	if err != nil {
		return nil, translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	out := userEntityToService(m)
	groups, err := r.loadAllowedGroups(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	if v, ok := groups[id]; ok {
		out.AllowedGroups = v
	}
	reviewed, err := r.loadReviewedAtByUserIDs(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	if reviewedAt, ok := reviewed[id]; ok {
		out.ReviewedAt = &reviewedAt
	}
	return out, nil
}

func (r *userRepository) GetByEmail(ctx context.Context, email string) (*service.User, error) {
	m, err := r.lookupUserByEmail(ctx, email)
	if err != nil {
		return nil, err
	}

	out := userEntityToService(m)
	groups, err := r.loadAllowedGroups(ctx, []int64{m.ID})
	if err != nil {
		return nil, err
	}
	if v, ok := groups[m.ID]; ok {
		out.AllowedGroups = v
	}
	return out, nil
}

// lookupUserByEmail first uses the exact email index. The normalized fallback is
// only needed for legacy rows containing whitespace or case differences; using
// it for every login prevents the existing email index from serving this hot path.
func (r *userRepository) lookupUserByEmail(ctx context.Context, email string) (*dbent.User, error) {
	normalized := normalizeEmailLookupValue(email)
	if normalized == "" {
		return nil, service.ErrUserNotFound
	}
	matches, err := r.client.User.Query().Where(dbuser.EmailEQ(normalized)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		// 大小写/空白归一后可能仍有多行共享同一邮箱（历史脏数据），此时必须与
		// 模糊回退保持同一错误分支，不能静默选中第一行。
		return nil, fmt.Errorf("normalized email lookup matched multiple users for %q", strings.TrimSpace(email))
	}
	legacy, err := r.client.User.Query().
		Where(userEmailLookupPredicate(normalized)).
		Order(dbent.Asc(dbuser.FieldID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	if len(legacy) == 0 {
		return nil, service.ErrUserNotFound
	}
	if len(legacy) > 1 {
		return nil, fmt.Errorf("normalized email lookup matched multiple users for %q", strings.TrimSpace(email))
	}
	return legacy[0], nil
}

func (r *userRepository) Update(ctx context.Context, userIn *service.User, fields service.UserUpdateFields) error {
	if userIn == nil {
		return nil
	}
	// 空掩码代表调用方不改任何列，直接返回，避免产生一次无意义的整行写。
	if fields.IsEmpty() {
		return nil
	}

	// 使用 ent 事务包裹用户更新与 allowed_groups 同步，避免跨层事务不一致。
	tx, err := r.client.Tx(ctx)
	if err != nil && !errors.Is(err, dbent.ErrTxStarted) {
		return err
	}

	var txClient *dbent.Client
	txCtx := ctx
	if err == nil {
		defer func() { _ = tx.Rollback() }()
		txClient = tx.Client()
		txCtx = dbent.NewTxContext(ctx, tx)
	} else {
		// 已处于外部事务中（ErrTxStarted），复用当前事务 client 并由调用方负责提交/回滚。
		if existingTx := dbent.TxFromContext(ctx); existingTx != nil {
			txClient = existingTx.Client()
		} else {
			txClient = r.client
		}
	}

	// 邮箱唯一性锁与查重只在本次确实要改邮箱时才做：不改邮箱的更新既不需要
	// 串行化，也不该因为快照里的旧邮箱已被他人占用而报 ErrEmailExists。
	if fields.Email {
		releaseEmailLock, err := lockRepositoryScopedKeys(
			txCtx,
			txClient,
			txAwareSQLExecutor(txCtx, r.sql, r.client),
			normalizedEmailUniquenessLockKey(userIn.Email),
		)
		if err != nil {
			return err
		}
		defer releaseEmailLock()

		if err := ensureNormalizedEmailAvailableWithClient(txCtx, txClient, userIn.ID, userIn.Email); err != nil {
			return err
		}
	}

	existing, err := clientFromContext(txCtx, txClient).User.Get(txCtx, userIn.ID)
	if err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	oldEmail := existing.Email

	updateOp := txClient.User.UpdateOneID(userIn.ID)
	if fields.Email {
		updateOp = updateOp.SetEmail(userIn.Email)
	}
	if fields.Username {
		updateOp = updateOp.SetUsername(userIn.Username)
	}
	if fields.Notes {
		updateOp = updateOp.SetNotes(userIn.Notes)
	}
	if fields.PasswordHash {
		updateOp = updateOp.SetPasswordHash(userIn.PasswordHash)
	}
	if fields.Role {
		updateOp = updateOp.SetRole(userIn.Role)
	}
	if fields.Concurrency {
		updateOp = updateOp.SetConcurrency(userIn.Concurrency)
	}
	if fields.RPMLimit {
		updateOp = updateOp.SetRpmLimit(userIn.RPMLimit)
	}
	if fields.Status {
		updateOp = updateOp.SetStatus(userIn.Status)
	}
	if fields.RestrictPublicGroups {
		updateOp = updateOp.SetRestrictPublicGroups(userIn.RestrictPublicGroups)
	}
	if fields.BalanceNotifySettings {
		updateOp = updateOp.
			SetBalanceNotifyEnabled(userIn.BalanceNotifyEnabled).
			SetBalanceNotifyThresholdType(userIn.BalanceNotifyThresholdType).
			SetNillableBalanceNotifyThreshold(userIn.BalanceNotifyThreshold)
		if userIn.BalanceNotifyThreshold == nil {
			updateOp = updateOp.ClearBalanceNotifyThreshold()
		}
	}
	if fields.BalanceNotifyExtraEmails {
		updateOp = updateOp.SetBalanceNotifyExtraEmails(marshalExtraEmails(userIn.BalanceNotifyExtraEmails))
	}
	if fields.SignupSource && userIn.SignupSource != "" {
		updateOp = updateOp.SetSignupSource(userIn.SignupSource)
	}
	if fields.LastLoginAt && userIn.LastLoginAt != nil {
		updateOp = updateOp.SetLastLoginAt(*userIn.LastLoginAt)
	}
	if fields.LastActiveAt && userIn.LastActiveAt != nil {
		updateOp = updateOp.SetLastActiveAt(*userIn.LastActiveAt)
	}
	updated, err := updateOp.Save(txCtx)
	if err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, service.ErrEmailExists)
	}

	if fields.AllowedGroups {
		if err := r.syncUserAllowedGroupsWithClient(txCtx, txClient, updated.ID, userIn.AllowedGroups); err != nil {
			return err
		}
	}
	// 停用或降级时在同一事务内吊销 MCP 授权，恢复账号或角色后旧授权不会复活。
	disabled := fields.Status && updated.Status != existing.Status && updated.Status != service.StatusActive
	demoted := fields.Role && updated.Role != existing.Role && updated.Role != service.RoleAdmin
	if disabled || demoted {
		exec := txAwareSQLExecutor(txCtx, r.sql, r.client)
		if exec == nil {
			return fmt.Errorf("sql executor is not configured")
		}
		if err := revokeMCPGrants(txCtx, exec, updated.ID, !disabled, time.Now().UTC()); err != nil {
			return err
		}
	}
	// 始终以库中的邮箱为准补齐 email 身份：未改邮箱时 updated.Email == oldEmail，
	// 这里退化为幂等的身份补写，与改邮箱前的行为一致。
	if err := replaceEmailAuthIdentityWithClient(txCtx, txClient, updated.ID, oldEmail, updated.Email, "user_repo_update"); err != nil {
		return err
	}

	if tx != nil {
		if err := tx.Commit(); err != nil {
			return err
		}
	}

	userIn.UpdatedAt = updated.UpdatedAt
	return nil
}

func ensureEmailAuthIdentityWithClient(ctx context.Context, client *dbent.Client, userID int64, email string, source string) error {
	client = clientFromContext(ctx, client)
	if client == nil || userID <= 0 {
		return nil
	}

	subject := normalizeEmailAuthIdentitySubject(email)
	if subject == "" {
		return nil
	}

	if err := client.AuthIdentity.Create().
		SetUserID(userID).
		SetProviderType("email").
		SetProviderKey("email").
		SetProviderSubject(subject).
		SetVerifiedAt(time.Now().UTC()).
		SetMetadata(map[string]any{"source": source}).
		OnConflictColumns(
			authidentity.FieldProviderType,
			authidentity.FieldProviderKey,
			authidentity.FieldProviderSubject,
		).
		DoNothing().
		Exec(ctx); err != nil {
		if !isSQLNoRowsError(err) {
			return err
		}
	}

	identity, err := client.AuthIdentity.Query().
		Where(
			authidentity.ProviderTypeEQ("email"),
			authidentity.ProviderKeyEQ("email"),
			authidentity.ProviderSubjectEQ(subject),
		).
		Only(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil
		}
		return err
	}
	if identity.UserID != userID {
		return ErrAuthIdentityOwnershipConflict
	}
	return nil
}

func replaceEmailAuthIdentityWithClient(ctx context.Context, client *dbent.Client, userID int64, oldEmail, newEmail string, source string) error {
	newSubject := normalizeEmailAuthIdentitySubject(newEmail)
	if err := ensureEmailAuthIdentityWithClient(ctx, client, userID, newEmail, source); err != nil {
		return err
	}

	oldSubject := normalizeEmailAuthIdentitySubject(oldEmail)
	if oldSubject == "" || oldSubject == newSubject {
		return nil
	}

	_, err := clientFromContext(ctx, client).AuthIdentity.Delete().
		Where(
			authidentity.UserIDEQ(userID),
			authidentity.ProviderTypeEQ("email"),
			authidentity.ProviderKeyEQ("email"),
			authidentity.ProviderSubjectEQ(oldSubject),
		).
		Exec(ctx)
	return err
}

func normalizeEmailAuthIdentitySubject(email string) string {
	normalized := strings.ToLower(strings.TrimSpace(email))
	if normalized == "" {
		return ""
	}
	if strings.HasSuffix(normalized, service.LinuxDoConnectSyntheticEmailDomain) ||
		strings.HasSuffix(normalized, service.OIDCConnectSyntheticEmailDomain) ||
		strings.HasSuffix(normalized, service.WeChatConnectSyntheticEmailDomain) ||
		strings.HasSuffix(normalized, service.DingTalkConnectSyntheticEmailDomain) {
		return ""
	}
	return normalized
}

func (r *userRepository) Delete(ctx context.Context, id int64) error {
	// 复用 context 中已存在的事务（如 AdminService.DeleteUser 把删 Key 与删 User 包在同一事务中），
	// 由调用方负责提交/回滚，保证两者的原子性。
	if existingTx := dbent.TxFromContext(ctx); existingTx != nil {
		return r.deleteUser(ctx, existingTx.Client(), id)
	}

	tx, err := r.client.Tx(ctx)
	if err != nil && !errors.Is(err, dbent.ErrTxStarted) {
		return translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	exec := r.client
	if err == nil {
		defer func() { _ = tx.Rollback() }()
		exec = tx.Client()
	}
	// err == dbent.ErrTxStarted 时复用当前事务（exec = r.client）。

	if err := r.deleteUser(ctx, exec, id); err != nil {
		return err
	}

	if tx != nil {
		if err := tx.Commit(); err != nil {
			return translatePersistenceError(err, service.ErrUserNotFound, nil)
		}
	}
	return nil
}

// deleteUser 在给定 client（可能是外部事务 client）上删除用户及其身份关联记录，自身不开启/提交事务。
func (r *userRepository) deleteUser(ctx context.Context, exec *dbent.Client, id int64) error {
	identityIDs, err := exec.AuthIdentity.Query().
		Where(authidentity.UserIDEQ(id)).
		IDs(ctx)
	if err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	if len(identityIDs) > 0 {
		if _, err := exec.IdentityAdoptionDecision.Update().
			Where(identityadoptiondecision.IdentityIDIn(identityIDs...)).
			ClearIdentityID().
			Save(ctx); err != nil {
			return translatePersistenceError(err, service.ErrUserNotFound, nil)
		}
		if _, err := exec.AuthIdentityChannel.Delete().
			Where(authidentitychannel.IdentityIDIn(identityIDs...)).
			Exec(ctx); err != nil {
			return translatePersistenceError(err, service.ErrUserNotFound, nil)
		}
		if _, err := exec.AuthIdentity.Delete().
			Where(authidentity.UserIDEQ(id)).
			Exec(ctx); err != nil {
			return translatePersistenceError(err, service.ErrUserNotFound, nil)
		}
	}

	affected, err := exec.User.Delete().Where(dbuser.IDEQ(id)).Exec(ctx)
	if err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	if affected == 0 {
		return service.ErrUserNotFound
	}
	return nil
}

func (r *userRepository) List(ctx context.Context, params pagination.PaginationParams) ([]service.User, *pagination.PaginationResult, error) {
	return r.ListWithFilters(ctx, params, service.UserListFilters{})
}

// SearchUsersBrief 是管理端 Usage 页 User 自动补全专用的轻量搜索。
// 与 ListUsers 不同，它只做一次 SELECT（id/email/deleted_at），不统计总数、
// 不做任何 usage_logs / 订阅 / 分组倍率 / 充值富化，避免每次按键都触发
// GetSharedUsageIPs 的近 10 天全表聚合。包含已软删除用户（与旧行为一致，
// 前端会把 deleted 排到末尾）。
func (r *userRepository) SearchUsersBrief(ctx context.Context, keyword string, limit int) ([]service.BriefUser, error) {
	search := strings.TrimSpace(keyword)
	if search == "" || limit <= 0 {
		return []service.BriefUser{}, nil
	}

	userCtx := mixins.SkipSoftDelete(ctx)
	q := r.client.User.Query()

	or := []predicate.User{
		dbuser.EmailContainsFold(search),
		dbuser.UsernameContainsFold(search),
		dbuser.HasAPIKeysWith(apikey.KeyContainsFold(search)),
	}
	if id, err := strconv.ParseInt(search, 10, 64); err == nil && id > 0 {
		or = append(or, dbuser.IDEQ(id))
	}
	q = q.Where(dbuser.Or(or...))

	rows, err := q.
		Select(dbuser.FieldID, dbuser.FieldEmail, dbuser.FieldDeletedAt).
		Order(dbent.Asc(dbuser.FieldEmail), dbent.Asc(dbuser.FieldID)).
		Limit(limit).
		All(userCtx)
	if err != nil {
		return nil, err
	}

	out := make([]service.BriefUser, 0, len(rows))
	for _, row := range rows {
		out = append(out, service.BriefUser{
			ID:      row.ID,
			Email:   row.Email,
			Deleted: row.DeletedAt != nil,
		})
	}
	return out, nil
}

func (r *userRepository) ListWithFilters(ctx context.Context, params pagination.PaginationParams, filters service.UserListFilters) ([]service.User, *pagination.PaginationResult, error) {
	// SkipSoftDelete 仅作用于 User 身份解析（下方 Count/All）；订阅、分组等关联实体沿用原始 ctx，避免穿透到这些同样带软删除的实体而带出已删除行。
	userCtx := ctx
	if filters.IncludeDeleted {
		userCtx = mixins.SkipSoftDelete(ctx)
	}

	q := r.client.User.Query()

	if filters.Status != "" {
		q = q.Where(dbuser.StatusEQ(filters.Status))
	}
	if filters.Role != "" {
		q = q.Where(dbuser.RoleEQ(filters.Role))
	}
	if filters.Search != "" {
		search := strings.TrimSpace(filters.Search)
		// 纯数字输入额外按用户 ID 精确匹配，与模糊字段并存（OR），避免备注含数字时漏匹配。
		or := []predicate.User{
			dbuser.EmailContainsFold(search),
			dbuser.UsernameContainsFold(search),
			dbuser.NotesContainsFold(search),
			dbuser.HasAPIKeysWith(apikey.KeyContainsFold(search)),
		}
		if id, err := strconv.ParseInt(search, 10, 64); err == nil && id > 0 {
			or = append(or, dbuser.IDEQ(id))
		}
		// 仅空白字符输入不加任何搜索条件，避免 ContainsFold("") 命中全表。
		if search != "" {
			q = q.Where(dbuser.Or(or...))
		}
	}

	if filters.GroupName != "" {
		q = q.Where(dbuser.HasAllowedGroupsWith(
			dbgroup.NameContainsFold(filters.GroupName),
		))
	}

	if filters.APIKeyGroupID > 0 {
		// 按"API Key 实际绑定的分组"过滤：用户只要有任意一个未软删除的 API Key
		// 绑定到该分组即命中（EXISTS 语义）。
		// 注意：SoftDeleteMixin 的拦截器不会自动下沉到 HasAPIKeysWith 子查询，
		// 必须显式加 apikey.DeletedAtIsNil()，否则已软删除的 key 会污染过滤结果。
		q = q.Where(dbuser.HasAPIKeysWith(
			apikey.GroupIDEQ(filters.APIKeyGroupID),
			apikey.DeletedAtIsNil(),
		))
	}

	if filters.Mark != "" {
		switch filters.Mark {
		case service.UserMarkSuspect, service.UserMarkAbnormal:
			q = q.Where(dbuser.RiskLevelEQ(filters.Mark))
		case service.UserMarkRecharged:
			q = q.Where(userRechargedPredicate())
		case service.UserMarkReviewed:
			q = q.Where(userReviewedPredicate())
		}
	}

	// If attribute filters are specified, we need to filter by user IDs first
	var allowedUserIDs []int64
	if len(filters.Attributes) > 0 {
		var attrErr error
		allowedUserIDs, attrErr = r.filterUsersByAttributes(ctx, filters.Attributes)
		if attrErr != nil {
			return nil, nil, attrErr
		}
		if len(allowedUserIDs) == 0 {
			// No users match the attribute filters
			return []service.User{}, paginationResultFromTotal(0, params), nil
		}
		q = q.Where(dbuser.IDIn(allowedUserIDs...))
	}

	total, err := q.Clone().Count(userCtx)
	if err != nil {
		return nil, nil, err
	}

	usersQuery := q.
		Offset(params.Offset()).
		Limit(params.Limit())
	for _, order := range userListOrder(params) {
		usersQuery = usersQuery.Order(order)
	}

	users, err := usersQuery.All(userCtx)
	if err != nil {
		return nil, nil, err
	}

	outUsers := make([]service.User, 0, len(users))
	if len(users) == 0 {
		return outUsers, paginationResultFromTotal(int64(total), params), nil
	}

	userIDs := make([]int64, 0, len(users))
	userMap := make(map[int64]*service.User, len(users))
	for i := range users {
		userIDs = append(userIDs, users[i].ID)
		u := userEntityToService(users[i])
		outUsers = append(outUsers, *u)
		userMap[u.ID] = &outUsers[len(outUsers)-1]
	}

	shouldLoadSubscriptions := filters.IncludeSubscriptions == nil || *filters.IncludeSubscriptions
	if shouldLoadSubscriptions {
		// Batch load active subscriptions with groups to avoid N+1.
		subs, err := r.client.UserSubscription.Query().
			Where(
				usersubscription.UserIDIn(userIDs...),
				usersubscription.StatusEQ(service.SubscriptionStatusActive),
			).
			WithGroup().
			All(ctx)
		if err != nil {
			return nil, nil, err
		}

		for i := range subs {
			if u, ok := userMap[subs[i].UserID]; ok {
				u.Subscriptions = append(u.Subscriptions, *userSubscriptionEntityToService(subs[i]))
			}
		}
	}

	allowedGroupsByUser, err := r.loadAllowedGroups(ctx, userIDs)
	if err != nil {
		return nil, nil, err
	}
	for id, u := range userMap {
		if groups, ok := allowedGroupsByUser[id]; ok {
			u.AllowedGroups = groups
		}
	}

	// 「充过值」标注：以订单管理里存在「支付成功」的支付订单为准。
	// 不再参考 users.total_recharged —— 它会被兑换码、管理员调账和邀请返利提现一起累加，
	// 会把"提现返利"的用户误标成充过值。
	rechargedByUser, err := r.loadRechargedUserIDs(ctx, userIDs)
	if err != nil {
		return nil, nil, err
	}
	for id, u := range userMap {
		u.Recharged = rechargedByUser[id]
	}

	// 「已复核」状态：与自动风控豁免同源（user_risk_review_exemptions，迁移 253）。
	// 只做展示，不参与鉴权/限流/计费；与 risk_level 正交，已复核用户仍可被手动禁用。
	reviewedByUser, err := r.loadReviewedAtByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, nil, err
	}
	for id, u := range userMap {
		if reviewedAt, ok := reviewedByUser[id]; ok {
			t := reviewedAt
			u.ReviewedAt = &t
		}
	}

	return outUsers, paginationResultFromTotal(int64(total), params), nil
}

// HasPaidRecharge 判断用户是否存在支付成功的订单（余额充值或订阅购买均可）。
// 只认支付系统的真实付款：兑换码、管理员调账、邀请返利提现都不算「充值」；
// 订阅用户同样是付费用户，因此 order_type 同时包含 balance 与 subscription，
// 与 userRechargedPredicate（后台「已充值」筛选口径）保持一致。
func (r *userRepository) HasPaidRecharge(ctx context.Context, userID int64) (bool, error) {
	if userID <= 0 {
		return false, nil
	}
	client := clientFromContext(ctx, r.client)
	if client == nil {
		return false, nil
	}
	return client.PaymentOrder.Query().Where(
		paymentorder.UserIDEQ(userID),
		paymentorder.OrderTypeIn(payment.OrderTypeBalance, payment.OrderTypeSubscription),
		paymentorder.PaidAtNotNil(),
		paymentorder.StatusIn("PAID", "RECHARGING", "COMPLETED"),
	).Exist(ctx)
}

// SumPaidRechargeAmount 返回用户累计成功支付的金额（美元，实付 pay_amount，不含充值赠送），
// 用于封顶每小时赠送额度。口径与 HasPaidRecharge 一致：余额充值 + 订阅购买。
func (r *userRepository) SumPaidRechargeAmount(ctx context.Context, userID int64) (float64, error) {
	if userID <= 0 {
		return 0, nil
	}
	client := clientFromContext(ctx, r.client)
	if client == nil {
		return 0, nil
	}
	sum, err := client.PaymentOrder.Query().Where(
		paymentorder.UserIDEQ(userID),
		paymentorder.OrderTypeIn(payment.OrderTypeBalance, payment.OrderTypeSubscription),
		paymentorder.PaidAtNotNil(),
		paymentorder.StatusIn("PAID", "RECHARGING", "COMPLETED"),
	).Aggregate(dbent.Sum(paymentorder.FieldPayAmount)).Float64(ctx)
	if err != nil {
		return 0, err
	}
	return sum, nil
}

// MediaPaidQuota 返回用户媒体生成可用的真实充值额度三元组：
//   - paidTotal：计入规则生效时间后的累计实付（pay_amount，不含 bonus_amount）× 倍数系数；
//   - spent：对应账本列的累计媒体消费（生效时间未配置走 spent_usd，已配置走 spent_since_effective_at）；
//   - remaining：max(0, paidTotal - spent)
//
// 与 HasPaidRecharge / SumPaidRechargeAmount 同源：管理员调账、兑换码、邀请返利不计入。
func (r *userRepository) MediaPaidQuota(ctx context.Context, userID int64) (float64, float64, float64, error) {
	if userID <= 0 {
		return 0, 0, 0, nil
	}
	if r.sql == nil {
		return 0, 0, 0, nil
	}
	cfg := r.quotaConfig(ctx)
	var effectiveAt any
	if cfg.EffectiveAt != nil {
		effectiveAt = *cfg.EffectiveAt
	}
	paidRows, err := r.sql.QueryContext(ctx, `
SELECT COALESCE(SUM(pay_amount), 0)
FROM payment_orders
WHERE user_id = $1
  AND paid_at IS NOT NULL
  AND ($2::timestamptz IS NULL OR paid_at >= $2::timestamptz)
  AND status IN ('PAID', 'RECHARGING', 'COMPLETED')
  AND order_type IN ('balance', 'subscription')
`, userID, effectiveAt)
	if err != nil {
		return 0, 0, 0, err
	}
	var paidSum float64
	if paidRows.Next() {
		if err := paidRows.Scan(&paidSum); err != nil {
			_ = paidRows.Close()
			return 0, 0, 0, err
		}
	}
	err = paidRows.Err()
	_ = paidRows.Close()
	if err != nil {
		return 0, 0, 0, err
	}

	spentRows, err := r.sql.QueryContext(ctx, `
SELECT COALESCE(CASE WHEN $2::timestamptz IS NULL THEN spent_usd ELSE spent_since_effective_at END, 0)
FROM user_media_paid_usage
WHERE user_id = $1
`, userID, effectiveAt)
	if err != nil {
		return 0, 0, 0, err
	}
	var spent float64
	if spentRows.Next() {
		if err := spentRows.Scan(&spent); err != nil {
			_ = spentRows.Close()
			return 0, 0, 0, err
		}
	}
	err = spentRows.Err()
	_ = spentRows.Close()
	if err != nil {
		return 0, 0, 0, err
	}
	paidTotal, spentTotal, remaining := service.EffectiveMediaPaidQuota(cfg, paidSum, spent)
	return paidTotal, spentTotal, remaining, nil
}

// loadRechargedUserIDs 返回给定用户中「有支付成功的支付订单」的集合。
// 口径只看订单管理（payment_orders），不再把兑换码、管理员调账或邀请返利提现算作充值。
func (r *userRepository) loadRechargedUserIDs(ctx context.Context, userIDs []int64) (map[int64]bool, error) {
	out := make(map[int64]bool, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	client := clientFromContext(ctx, r.client)
	if client == nil {
		return out, nil
	}
	rows, err := client.QueryContext(ctx, `
SELECT DISTINCT user_id
FROM payment_orders
WHERE user_id = ANY($1)
  AND paid_at IS NOT NULL
  AND status IN ('PAID', 'RECHARGING', 'COMPLETED')`, pq.Array(userIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// loadReviewedAtByUserIDs 返回给定用户中「已人工复核放行」的时间。
// 状态源与风控豁免同源（user_risk_review_exemptions，迁移 253）：命中即豁免自动风控。
// 一次批量查询避免管理端用户列表 N+1；仅用于展示，不参与鉴权/限流/计费。
func (r *userRepository) loadReviewedAtByUserIDs(ctx context.Context, userIDs []int64) (map[int64]time.Time, error) {
	out := make(map[int64]time.Time, len(userIDs))
	if len(userIDs) == 0 || r.sql == nil {
		return out, nil
	}
	rows, err := r.sql.QueryContext(ctx, `
SELECT user_id, reviewed_at
FROM user_risk_review_exemptions
WHERE user_id = ANY($1)`, pq.Array(userIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var id int64
		var reviewedAt time.Time
		if err := rows.Scan(&id, &reviewedAt); err != nil {
			return nil, err
		}
		out[id] = reviewedAt
	}
	return out, rows.Err()
}

// userReviewedPredicate 匹配「已复核」的用户：
// user_risk_review_exemptions 中存在该用户（管理员人工放行，豁免自动风控）。
func userReviewedPredicate() predicate.User {
	return predicate.User(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			b.WriteString("EXISTS (SELECT 1 FROM user_risk_review_exemptions e WHERE e.user_id = ").
				Ident(s.C(dbuser.FieldID)).
				WriteString(")")
		}))
	})
}

// userRechargedPredicate 匹配「充过值」的用户：
// 订单管理（payment_orders）中存在支付成功的支付订单。
func userRechargedPredicate() predicate.User {
	return predicate.User(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			b.WriteString("EXISTS (SELECT 1 FROM payment_orders po WHERE po.user_id = ").
				Ident(s.C(dbuser.FieldID)).
				WriteString(" AND po.paid_at IS NOT NULL AND po.status IN ('PAID', 'RECHARGING', 'COMPLETED'))")
		}))
	})
}

func userListOrder(params pagination.PaginationParams) []func(*entsql.Selector) {
	sortBy := strings.ToLower(strings.TrimSpace(params.SortBy))
	sortOrder := params.NormalizedSortOrder(pagination.SortOrderDesc)

	if sortBy == "last_used_at" {
		return userLastUsedAtOrder(sortOrder)
	}

	var field string
	defaultField := true
	nullsLastField := false
	switch sortBy {
	case "email":
		field = dbuser.FieldEmail
		defaultField = false
	case "username":
		field = dbuser.FieldUsername
		defaultField = false
	case "role":
		field = dbuser.FieldRole
		defaultField = false
	case "balance":
		field = dbuser.FieldBalance
		defaultField = false
	case "concurrency":
		field = dbuser.FieldConcurrency
		defaultField = false
	case "status":
		field = dbuser.FieldStatus
		defaultField = false
	case "created_at":
		field = dbuser.FieldCreatedAt
		defaultField = false
	case "last_active_at":
		field = dbuser.FieldLastActiveAt
		defaultField = false
		nullsLastField = true
	default:
		field = dbuser.FieldID
	}

	if sortOrder == pagination.SortOrderAsc {
		if defaultField && field == dbuser.FieldID {
			return []func(*entsql.Selector){dbent.Asc(dbuser.FieldID)}
		}
		if nullsLastField {
			return []func(*entsql.Selector){
				entsql.OrderByField(field, entsql.OrderNullsLast()).ToFunc(),
				dbent.Asc(dbuser.FieldID),
			}
		}
		return []func(*entsql.Selector){dbent.Asc(field), dbent.Asc(dbuser.FieldID)}
	}
	if defaultField && field == dbuser.FieldID {
		return []func(*entsql.Selector){dbent.Desc(dbuser.FieldID)}
	}
	if nullsLastField {
		return []func(*entsql.Selector){
			entsql.OrderByField(field, entsql.OrderDesc(), entsql.OrderNullsLast()).ToFunc(),
			dbent.Desc(dbuser.FieldID),
		}
	}
	return []func(*entsql.Selector){dbent.Desc(field), dbent.Desc(dbuser.FieldID)}
}

func (r *userRepository) GetLatestUsedAtByUserIDs(ctx context.Context, userIDs []int64) (map[int64]*time.Time, error) {
	meta, err := r.GetLatestUsageMetaByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]*time.Time, len(meta))
	for userID, item := range meta {
		if item.LastUsedAt != nil {
			result[userID] = item.LastUsedAt
		}
	}
	return result, nil
}

// GetLatestUsageMetaByUserIDs 一次读取用户最后调用时间与最后一条携带非空 IP 的调用来源 IP。
// 两个 LATERAL 各自对单个用户走一次按时间排序的索引，避免原先两次聚合扫描 usage_logs。
// 注意：IP 必须按「最近一条 ip_address 非空」取，不能取最近一条日志的 IP——否则用户
// 最后一条日志恰好没有 IP 时，管理端展示的「最后使用 IP」会凭空消失（与旧行为不一致）。
func (r *userRepository) GetLatestUsageMetaByUserIDs(ctx context.Context, userIDs []int64) (map[int64]service.UserUsageMeta, error) {
	result := make(map[int64]service.UserUsageMeta, len(userIDs))
	if len(userIDs) == 0 {
		return result, nil
	}
	if r.sql == nil {
		return nil, fmt.Errorf("sql executor is not configured")
	}

	const query = `
		SELECT u.id, COALESCE(latest.created_at, 'epoch'::timestamptz), COALESCE(latest_ip.ip_address, '')
		FROM unnest($1::bigint[]) AS u(id)
		LEFT JOIN LATERAL (
			SELECT created_at
			FROM usage_logs
			WHERE user_id = u.id
			ORDER BY created_at DESC, id DESC
			LIMIT 1
		) AS latest ON TRUE
		LEFT JOIN LATERAL (
			SELECT ip_address
			FROM usage_logs
			WHERE user_id = u.id
			  AND ip_address IS NOT NULL
			  AND ip_address <> ''
			ORDER BY created_at DESC, id DESC
			LIMIT 1
		) AS latest_ip ON TRUE
	`

	rows, err := r.sql.QueryContext(ctx, query, pq.Array(userIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var (
			userID     int64
			lastUsedAt time.Time
			lastUsedIP string
		)
		if scanErr := rows.Scan(&userID, &lastUsedAt, &lastUsedIP); scanErr != nil {
			return nil, scanErr
		}
		meta := service.UserUsageMeta{LastUsedIP: lastUsedIP}
		// epoch 是「该用户没有任何 usage_logs」的哨兵值，此时不设置 LastUsedAt。
		if !lastUsedAt.IsZero() && lastUsedAt.Unix() > 0 {
			ts := lastUsedAt.UTC()
			meta.LastUsedAt = &ts
		}
		result[userID] = meta
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *userRepository) GetLatestUsedAtByUserID(ctx context.Context, userID int64) (*time.Time, error) {
	latestByUserID, err := r.GetLatestUsedAtByUserIDs(ctx, []int64{userID})
	if err != nil {
		return nil, err
	}
	return latestByUserID[userID], nil
}

// GetLatestUsedIPByUserIDs 返回每个用户最近一次 API 调用使用的客户端 IP
// （取自 usage_logs 中该用户最近一条带有效 IP 的记录）。无记录或 IP 为空串的用户不会出现在结果中。
func (r *userRepository) GetLatestUsedIPByUserIDs(ctx context.Context, userIDs []int64) (map[int64]string, error) {
	result := make(map[int64]string, len(userIDs))
	if len(userIDs) == 0 {
		return result, nil
	}
	meta, err := r.GetLatestUsageMetaByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	for userID, item := range meta {
		if item.LastUsedIP != "" {
			result[userID] = item.LastUsedIP
		}
	}
	return result, nil
}

// sharedUsageIPsSQL 管理端展示用：最近 10 天内被 ≥5 个不同用户使用过的 IP。
// 口径与共享 IP 扫描的长期禁用档一致（sharedIPRiskMinUsers=5/10 天）：
// 展示标「可疑」的 IP 同时会被扫描自动 abnormal 禁用 + 扣费（用户拍板 2026-11-20）。
const sharedUsageIPsSQL = `
	SELECT ip_address
	FROM (
		SELECT ip_address, user_id
		FROM usage_logs
		WHERE ip_address IS NOT NULL
		  AND ip_address <> ''
		  AND created_at >= now() - interval '10 days'
		GROUP BY ip_address, user_id
	) distinct_ip_users
	GROUP BY ip_address
	HAVING COUNT(*) >= 5
`

// GetSharedUsageIPs 返回「最近 10 天内被 ≥5 个不同用户使用过」的客户端 IP 集合。
// 用于管理端 Suspect 打标：某用户的最后使用 IP 若落在此集合，说明该 IP 同时被多个账号共用。
// 阈值 5 为运营尺度（原为 2）；放宽以兼容公司/NAT/代理下的正常多人共用。
// 注：查询先按 (ip_address, user_id) 去重再计数，避免在 COUNT(DISTINCT) 内重复排序，
// 可命中 idx_usage_logs_created_ip_user 的覆盖索引；短 TTL 缓存吸收管理端重复刷新。
func (r *userRepository) GetSharedUsageIPs(ctx context.Context) (map[string]bool, error) {
	// Short-TTL cache: this aggregation scans all usage_logs in the 10-day window
	// and is triggered on every admin user list page. Serve repeated reads from
	// memory; return a copy so callers cannot mutate the cached set.
	const sharedIPsTTL = 30 * time.Second
	r.sharedIPsMu.Lock()
	if r.sharedIPsCache != nil && time.Since(r.sharedIPsCachedAt) < sharedIPsTTL {
		cached := make(map[string]bool, len(r.sharedIPsCache))
		for ip := range r.sharedIPsCache {
			cached[ip] = true
		}
		r.sharedIPsMu.Unlock()
		return cached, nil
	}
	r.sharedIPsMu.Unlock()

	result := make(map[string]bool)
	if r.sql == nil {
		return nil, fmt.Errorf("sql executor is not configured")
	}

	rows, err := r.sql.QueryContext(ctx, sharedUsageIPsSQL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var ipAddr string
		if scanErr := rows.Scan(&ipAddr); scanErr != nil {
			return nil, scanErr
		}
		result[ipAddr] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	r.sharedIPsMu.Lock()
	r.sharedIPsCache = result
	r.sharedIPsCachedAt = time.Now()
	r.sharedIPsMu.Unlock()
	// Return a copy so later callers cannot corrupt the cached set.
	cached := make(map[string]bool, len(result))
	for ip := range result {
		cached[ip] = true
	}
	return cached, nil
}

func userLastUsedAtOrder(sortOrder string) []func(*entsql.Selector) {
	orderExpr := func(direction, nulls string, tieOrder func(string) string) func(*entsql.Selector) {
		return func(s *entsql.Selector) {
			subquery := fmt.Sprintf("(SELECT MAX(created_at) FROM usage_logs WHERE user_id = %s)", s.C(dbuser.FieldID))
			s.OrderExpr(entsql.Expr(subquery + " " + direction + " NULLS " + nulls))
			s.OrderBy(tieOrder(s.C(dbuser.FieldID)))
		}
	}

	if sortOrder == pagination.SortOrderAsc {
		return []func(*entsql.Selector){
			orderExpr("ASC", "FIRST", entsql.Asc),
		}
	}
	return []func(*entsql.Selector){
		orderExpr("DESC", "LAST", entsql.Desc),
	}
}

// filterUsersByAttributes returns user IDs that match ALL the given attribute filters
func (r *userRepository) filterUsersByAttributes(ctx context.Context, attrs map[int64]string) ([]int64, error) {
	if len(attrs) == 0 {
		return nil, nil
	}

	if r.sql == nil {
		return nil, fmt.Errorf("sql executor is not configured")
	}

	clauses := make([]string, 0, len(attrs))
	args := make([]any, 0, len(attrs)*2+1)
	argIndex := 1
	for attrID, value := range attrs {
		clauses = append(clauses, fmt.Sprintf("(attribute_id = $%d AND value ILIKE $%d)", argIndex, argIndex+1))
		args = append(args, attrID, "%"+value+"%")
		argIndex += 2
	}

	query := fmt.Sprintf(
		`SELECT user_id
		 FROM user_attribute_values
		 WHERE %s
		 GROUP BY user_id
		 HAVING COUNT(DISTINCT attribute_id) = $%d`,
		strings.Join(clauses, " OR "),
		argIndex,
	)
	args = append(args, len(attrs))

	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	result := make([]int64, 0)
	for rows.Next() {
		var userID int64
		if scanErr := rows.Scan(&userID); scanErr != nil {
			return nil, scanErr
		}
		result = append(result, userID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *userRepository) UpdateBalance(ctx context.Context, id int64, amount float64) error {
	client := clientFromContext(ctx, r.client)
	update := client.User.Update().Where(dbuser.IDEQ(id)).AddBalance(amount)
	// Track cumulative recharge amount for percentage-based notifications
	if amount > 0 {
		update = update.AddTotalRecharged(amount)
	}
	n, err := update.Save(ctx)
	if err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	if n == 0 {
		return service.ErrUserNotFound
	}
	return nil
}

func (r *userRepository) ApplyRedeemBalanceAdjustment(ctx context.Context, id int64, delta float64) error {
	const updateSQL = `
		UPDATE users
		SET balance = GREATEST(balance + $1, 0), updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
	`
	client := clientFromContext(ctx, r.client)
	result, err := client.ExecContext(ctx, updateSQL, delta, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrUserNotFound
	}
	return nil
}

// DeductBalance 扣除用户余额
// 透支策略：允许余额变为负数，确保当前请求能够完成
// 中间件会阻止余额 <= 0 的用户发起后续请求
//
// 余额硬下限（billing.max_balance_overdraft，默认 1.0）：透支兜底最多把余额扣到
// -floor，超出部分不再写入（与 usage_billing 结算口径一致）；floor<=0 沿用无下限旧行为。
func (r *userRepository) DeductBalance(ctx context.Context, id int64, amount float64) error {
	client := clientFromContext(ctx, r.client)
	n, err := client.User.Update().
		Where(dbuser.IDEQ(id), dbuser.BalanceGTE(amount)).
		AddBalance(-amount).
		Save(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}

	if floor := r.balanceOverdraftFloor(); floor > 0 {
		res, err := client.ExecContext(ctx, `
			UPDATE users
			SET balance = GREATEST(balance - $1, ($3::numeric) * -1),
				updated_at = NOW()
			WHERE id = $2 AND deleted_at IS NULL
		`, amount, id, floor)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return service.ErrUserNotFound
		}
		return nil
	}

	n, err = client.User.Update().
		Where(dbuser.IDEQ(id)).
		AddBalance(-amount).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return service.ErrUserNotFound
	}
	return nil
}

// balanceOverdraftFloor 返回 DeductBalance 透支兜底允许的最大透支下限（正数）。
// 由 wire_gen.go 手工同步注入（SetMaxBalanceOverdraft）；未注入时为 0（旧行为）。
func (r *userRepository) balanceOverdraftFloor() float64 {
	if r == nil || r.maxBalanceOverdraft <= 0 {
		return 0
	}
	return r.maxBalanceOverdraft
}

// SetMaxBalanceOverdraft 注入余额透支硬下限（与 usageBillingRepository 同口径，
// wire_gen.go 手工同步调用）。
func (r *userRepository) SetMaxBalanceOverdraft(v float64) {
	if r == nil || v < 0 {
		return
	}
	r.maxBalanceOverdraft = v
}

// SetUserRepositoryBalanceOverdraft 可选配置注入入口：给实现了 SetMaxBalanceOverdraft
// 的 UserRepository（当前只有 *userRepository）注入 billing.max_balance_overdraft。
// 走类型断言而非改 service.UserRepository 大接口，避免牵动所有实现与测试桩。
func SetUserRepositoryBalanceOverdraft(repo service.UserRepository, cfg interface {
	GetBillingMaxBalanceOverdraft() float64
}) {
	setter, ok := repo.(interface{ SetMaxBalanceOverdraft(float64) })
	if !ok || cfg == nil {
		return
	}
	setter.SetMaxBalanceOverdraft(cfg.GetBillingMaxBalanceOverdraft())
}

// DeductAvailableBalance atomically deducts min(amount, max(balance, 0)).
// Unlike DeductBalance, this refund-specific operation never increases an
// existing deficit or permits a concurrent deduction to cause an overdraft.
// 退款冲销同时按实际扣减额回滚累计充值，避免 total_recharged 虚增影响
// 百分比余额通知阈值。
func (r *userRepository) DeductAvailableBalance(ctx context.Context, id int64, amount float64) (deducted float64, err error) {
	if amount < 0 {
		return 0, fmt.Errorf("deduction amount must be nonnegative")
	}
	const updateSQL = `
		WITH target AS (
			SELECT id, balance
			FROM users
			WHERE id = $2 AND deleted_at IS NULL
			FOR UPDATE
		), updated AS (
			UPDATE users AS u
			SET balance = target.balance - LEAST($1, GREATEST(target.balance, 0)),
				total_recharged = GREATEST(u.total_recharged - LEAST($1, GREATEST(target.balance, 0)), 0),
				updated_at = NOW()
			FROM target
			WHERE u.id = target.id AND u.deleted_at IS NULL
			RETURNING target.balance - u.balance AS deducted
		)
		SELECT deducted FROM updated
	`
	rows, err := clientFromContext(ctx, r.client).QueryContext(ctx, updateSQL, amount, id)
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()
	if !rows.Next() {
		if rowsErr := rows.Err(); rowsErr != nil {
			return 0, rowsErr
		}
		return 0, service.ErrUserNotFound
	}
	if err := rows.Scan(&deducted); err != nil {
		return 0, err
	}
	return deducted, rows.Err()
}

// AdjustBalance 原子地把 delta 累加到余额上，结果为负时整条语句不生效。
// 相比"读余额 → 算新值 → 整行写回"，这里把读与写压进同一条 UPDATE，
// 并发的计费扣款不会被旧快照覆盖。
func (r *userRepository) AdjustBalance(ctx context.Context, id int64, delta float64) (service.BalanceChange, error) {
	const updateSQL = `
		UPDATE users
		SET balance = balance + $1, updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL AND balance + $1 >= 0
		RETURNING balance - $1, balance
	`
	change, ok, err := scanBalanceChange(ctx, clientFromContext(ctx, r.client), updateSQL, delta, id)
	if err != nil {
		return service.BalanceChange{}, err
	}
	if ok {
		return change, nil
	}

	// 0 行既可能是用户不存在，也可能是余额不足以承受这次扣减，需要区分。
	current, err := r.currentBalance(ctx, id)
	if err != nil {
		return service.BalanceChange{}, err
	}
	return service.BalanceChange{Old: current, New: current + delta}, service.ErrBalanceNegative
}

// SetBalance 原子地把余额置为 value，并返回变更前后的值。
func (r *userRepository) SetBalance(ctx context.Context, id int64, value float64) (service.BalanceChange, error) {
	if value < 0 {
		// 连同当前余额一起返回，便于上层给出可读的错误信息。
		current, err := r.currentBalance(ctx, id)
		if err != nil {
			return service.BalanceChange{}, err
		}
		return service.BalanceChange{Old: current, New: value}, service.ErrBalanceNegative
	}
	const updateSQL = `
		UPDATE users AS u
		SET balance = $1, updated_at = NOW()
		FROM (SELECT id, balance FROM users WHERE id = $2 AND deleted_at IS NULL) AS prev
		WHERE u.id = prev.id AND u.deleted_at IS NULL
		RETURNING prev.balance, u.balance
	`
	change, ok, err := scanBalanceChange(ctx, clientFromContext(ctx, r.client), updateSQL, value, id)
	if err != nil {
		return service.BalanceChange{}, err
	}
	if !ok {
		return service.BalanceChange{}, service.ErrUserNotFound
	}
	return change, nil
}

// reduceBalanceToFloorSQL 原子地把余额降到 floor，仅当当前余额严格高于 floor 时命中。
//
// 这是 IP 一致性「减额度」处罚的幂等核心：条件写在 WHERE 里由数据库行锁保证，
// 并发的多个处罚请求只有一个会真正扣减；余额已 ≤ floor 时 0 行、不反向充值、
// 不写流水、不重复发邮件。RETURNING 旧值/新值供上层写调账流水。
const reduceBalanceToFloorSQL = `
		UPDATE users AS u
		SET balance = $1, updated_at = NOW()
		FROM (SELECT id, balance FROM users WHERE id = $2 AND deleted_at IS NULL) AS prev
		WHERE u.id = prev.id AND u.deleted_at IS NULL AND prev.balance > $1
		RETURNING prev.balance, u.balance
	`

// ReduceBalanceToFloor 把用户余额降到 floor（仅在余额更高时），返回变更前后的值。
// 0 行时用 currentBalance 区分「用户不存在」与「余额已达标」，后者返回 Old==New。
func (r *userRepository) ReduceBalanceToFloor(ctx context.Context, id int64, floor float64) (service.BalanceChange, error) {
	if floor < 0 {
		return service.BalanceChange{}, fmt.Errorf("invalid balance floor: %f", floor)
	}
	change, ok, err := scanBalanceChange(ctx, clientFromContext(ctx, r.client), reduceBalanceToFloorSQL, floor, id)
	if err != nil {
		return service.BalanceChange{}, err
	}
	if ok {
		return change, nil
	}
	current, err := r.currentBalance(ctx, id)
	if err != nil {
		return service.BalanceChange{}, err
	}
	return service.BalanceChange{Old: current, New: current}, nil
}

// currentBalance 读取用户当前余额，用户不存在时返回 ErrUserNotFound。
func (r *userRepository) currentBalance(ctx context.Context, id int64) (balance float64, err error) {
	rows, err := clientFromContext(ctx, r.client).QueryContext(ctx,
		`SELECT balance FROM users WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()
	if !rows.Next() {
		if rowsErr := rows.Err(); rowsErr != nil {
			return 0, rowsErr
		}
		return 0, service.ErrUserNotFound
	}
	if err := rows.Scan(&balance); err != nil {
		return 0, err
	}
	return balance, rows.Err()
}

// scanBalanceChange 执行一条 RETURNING 旧余额、新余额的语句。ok 为 false 表示语句未命中任何行。
func scanBalanceChange(ctx context.Context, client *dbent.Client, query string, args ...any) (change service.BalanceChange, ok bool, err error) {
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		return service.BalanceChange{}, false, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()
	if !rows.Next() {
		if rowsErr := rows.Err(); rowsErr != nil {
			return service.BalanceChange{}, false, rowsErr
		}
		return service.BalanceChange{}, false, nil
	}
	if err := rows.Scan(&change.Old, &change.New); err != nil {
		return service.BalanceChange{}, false, err
	}
	return change, true, rows.Err()
}

func (r *userRepository) UpdateConcurrency(ctx context.Context, id int64, amount int) error {
	client := clientFromContext(ctx, r.client)
	n, err := client.User.Update().Where(dbuser.IDEQ(id)).AddConcurrency(amount).Save(ctx)
	if err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	if n == 0 {
		return service.ErrUserNotFound
	}
	return nil
}

func (r *userRepository) ApplyRedeemConcurrencyAdjustment(ctx context.Context, id int64, delta int) error {
	const updateSQL = `
		UPDATE users
		SET concurrency = GREATEST(concurrency + $1, 0), updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
	`
	client := clientFromContext(ctx, r.client)
	result, err := client.ExecContext(ctx, updateSQL, delta, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrUserNotFound
	}
	return nil
}

// GrantRechargePerkOnce 在「每用户终身一次」的语义下，为该用户发放充值限流额度：
// 并发数 +concurrencyBonus、rpm_limit +rpmBonus。
//
// 幂等：先向 user_recharge_perks 以 user_id 主键 INSERT ... ON CONFLICT DO NOTHING 占位，
// 占位成功才在同一事务内执行加量，重复回调/并发履约不会重复叠加。
// 返回 granted=false 表示该用户此前已发放过。
func (r *userRepository) GrantRechargePerkOnce(ctx context.Context, userID, sourceOrderID int64, concurrencyBonus, rpmBonus int) (bool, error) {
	client := clientFromContext(ctx, r.client)

	tx, err := client.Tx(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `
		INSERT INTO user_recharge_perks (user_id, source_order_id, concurrency_bonus, rpm_bonus, created_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (user_id) DO NOTHING
		RETURNING user_id
	`, userID, sourceOrderID, concurrencyBonus, rpmBonus)
	if err != nil {
		return false, err
	}
	claimed := false
	if rows.Next() {
		claimed = true
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		_ = rows.Close()
		return false, rowsErr
	}
	_ = rows.Close()
	if !claimed {
		return false, tx.Commit()
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE users
		SET concurrency = GREATEST(concurrency + $1, 0),
			rpm_limit = GREATEST(rpm_limit + $2, 0),
			updated_at = NOW()
		WHERE id = $3 AND deleted_at IS NULL
	`, concurrencyBonus, rpmBonus, userID)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		return false, service.ErrUserNotFound
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// isRiskExemptByIDSQL 判断用户是否命中自动风控豁免。
// 命中任一即豁免：
//   - user_risk_review_exemptions（迁移 253，人工复核放行时写入）
//   - payment_orders（充过值/支付过 = 真实付费支持者；口径与 HasPaidRecharge 一致：
//     paid_at 非空 + PAID/RECHARGING/COMPLETED + 余额充值/订阅购买，
//     兑换码、管理员调账、邀请返利提现不算；user_id 有 idx_payment_orders_user_id 索引）
//
// 两条 EXISTS 用 OR 合并，一次往返；抽成常量便于在无真库的单测里断言 SQL 契约。
// 提过工单（ticket_flag / tickets）不再是豁免条件：工单是任何人都能提交的动作，
// 不能作为逃避一切自动处罚的凭据；只有真实付费或管理员人工复核才豁免。
// IP 白名单在 IPConsistencyService 内另用进程内设置缓存判断，不在此 SQL 内。
const isRiskExemptByIDSQL = `
SELECT EXISTS (
    SELECT 1 FROM user_risk_review_exemptions WHERE user_id = $1
) OR EXISTS (
    SELECT 1 FROM payment_orders
    WHERE user_id = $1 AND paid_at IS NOT NULL
      AND status IN ('PAID', 'RECHARGING', 'COMPLETED')
      AND order_type IN ('balance', 'subscription')
)
`

// listRiskExemptUserIDsSQL 批量豁免查询：复核放行 ∪ 真实充值付费。
// 条件与单用户版 isRiskExemptByIDSQL 完全一致，只是把 $1 换成 id 数组。
const listRiskExemptUserIDsSQL = `
SELECT DISTINCT user_id FROM user_risk_review_exemptions WHERE user_id = ANY($1)
UNION
SELECT DISTINCT user_id FROM payment_orders
WHERE user_id = ANY($1)
  AND paid_at IS NOT NULL
  AND status IN ('PAID', 'RECHARGING', 'COMPLETED')
  AND order_type IN ('balance', 'subscription')
`

// ListRiskExemptUserIDs 批量返回 ids 中命中自动风控豁免的用户集合。
// 供团伙风控批量处置使用：一次查询替代逐用户往返。
func (r *userRepository) ListRiskExemptUserIDs(ctx context.Context, ids []int64) (map[int64]struct{}, error) {
	if r.sql == nil {
		return nil, fmt.Errorf("sql executor is not configured")
	}
	exempt := make(map[int64]struct{}, len(ids))
	if len(ids) == 0 {
		return exempt, nil
	}
	rows, err := r.sql.QueryContext(ctx, listRiskExemptUserIDsSQL, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		exempt[id] = struct{}{}
	}
	return exempt, rows.Err()
}

// IsRiskExemptByID 查询用户是否命中自动风控豁免（复核放行 / 充值付费）。
// 由 service 层的 RiskExemptionChecker 调用并缓存，避免鉴权热路径每次查库。
func (r *userRepository) IsRiskExemptByID(ctx context.Context, id int64) (bool, error) {
	if r.sql == nil {
		return false, fmt.Errorf("sql executor is not configured")
	}
	rows, err := r.sql.QueryContext(ctx, isRiskExemptByIDSQL, id)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return false, err
		}
		return false, fmt.Errorf("risk exemption query returned no row for user %d", id)
	}
	var exempt bool
	if err := rows.Scan(&exempt); err != nil {
		return false, err
	}
	return exempt, nil
}

// BumpIPInconsistencyMark 给用户打「窗口内 IP 不一致」可疑标记（IP 一致性风控）。
// risk_level 只升不降：abnormal 保持 abnormal，否则置 suspect；
// reason 幂等追加进 risk_reasons（逗号分隔，已存在则不重复）。
// bumpIPInconsistencyMarkSQL IP 一致性风控的轻标记写入。
//
// 刻意写 ip_suspect 而非 suspect：suspect 会触发上一轮的待复核冻结闸门
// （禁建 Key + 网关 403），用在「3 个 IP」这一档会比「≥4 个 IP 才禁用」更严厉。
// 已经是 suspect/abnormal（真实冻结态）的账号保持不变，绝不降级。
const bumpIPInconsistencyMarkSQL = `
		UPDATE users
		SET risk_level = CASE
		        WHEN COALESCE(risk_level, '') IN ('abnormal', 'suspect') THEN risk_level
		        ELSE 'ip_suspect'
		    END,
		    risk_reasons = CASE
		        WHEN $2 = '' OR position($2 in COALESCE(risk_reasons, '')) > 0 THEN COALESCE(risk_reasons, '')
		        ELSE COALESCE(risk_reasons, '') || ',' || $2
		    END,
		    risk_updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL
	`

func (r *userRepository) BumpIPInconsistencyMark(ctx context.Context, id int64, reason string) error {
	result, err := clientFromContext(ctx, r.client).ExecContext(ctx, bumpIPInconsistencyMarkSQL, id, reason)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrUserNotFound
	}
	return nil
}

// clearUserRiskReviewSQL 管理员复核放行：清空风险标记、把 status 恢复 active，
// 并在同一语句里登记「已人工放行」豁免，供全量扫描跳过（见 listUserIDsForRiskScanSQL）。
//
// 一条 CTE 保证「清标记 + 写豁免」原子：不会出现用户已恢复正常却因豁免没写成功
// 而被下一次扫描标回待复核。UPDATE 未匹配到用户时 CTE 为空，INSERT 影响 0 行，
// 调用方据此返回 ErrUserNotFound；重复复核走 ON CONFLICT 刷新 reviewed_at。
// 抽成常量便于在无真库的单测里对 SQL 契约做断言（见 user_risk_review_sql_test.go）。
const clearUserRiskReviewSQL = `
WITH cleared AS (
	UPDATE users
	SET risk_level = '',
	    risk_reasons = '',
	    risk_updated_at = NULL,
	    status = 'active',
	    updated_at = NOW()
	WHERE id = $1 AND deleted_at IS NULL
	RETURNING id
)
INSERT INTO user_risk_review_exemptions (user_id, reviewed_at)
SELECT id, NOW() FROM cleared
ON CONFLICT (user_id) DO UPDATE SET reviewed_at = NOW()
`

// ClearUserRiskReview 清空用户的邀请注册风险标记、把 status 恢复 active，
// 并登记全量扫描豁免（迁移 253）。
// 这是「风险标记只升不降」的显式例外，仅允许两条用户主动的放行链路调用：
//  1. 管理员人工复核放行（adminServiceImpl.AdminReviewUserRisk）；
//  2. 在线支付充值成功后的自动解封（RedeemService.reactivateUserAfterRecharge）。
//
// 自动打标/扫描链路不得调用。豁免只作用于全量扫描：实时邀请绑定仍按新证据重新评估。
func (r *userRepository) ClearUserRiskReview(ctx context.Context, userID int64) error {
	result, err := clientFromContext(ctx, r.client).ExecContext(ctx, clearUserRiskReviewSQL, userID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrUserNotFound
	}
	return nil
}

// markUserReviewedSQL 只写「已复核」凭据，不碰 users.status / risk_level / risk_reasons，
// 也不动余额或写任何流水。
//
// 这是与 ClearUserRiskReview 刻意分开的第二个入口：现有 risk-review 带退款 + 清标记 +
// 恢复 active 的副作用，不能给一个「只是没风险标记、想显式盖章豁免自动扫描」的用户用——
// 那会把管理员已经手动禁用的账号误恢复为 active。只盖章入口不存在这个副作用。
//
// CTE 先确认用户存在且未软删，UPDATE 语义由 ON CONFLICT 刷新 reviewed_at 承担；
// 重复点击幂等，未匹配到用户时 affected=0，调用方据此返回 ErrUserNotFound。
// 抽成常量便于在无真库的单测里断言 SQL 契约（见 user_risk_review_sql_test.go）。
const markUserReviewedSQL = `
WITH valid AS (
	SELECT id FROM users WHERE id = $1 AND deleted_at IS NULL
)
INSERT INTO user_risk_review_exemptions (user_id, reviewed_at)
SELECT id, NOW() FROM valid
ON CONFLICT (user_id) DO UPDATE SET reviewed_at = NOW()
`

// MarkUserReviewed 把用户标记为「已复核」（只写 user_risk_review_exemptions）。
// 不返还扣减、不清风险标记、不改变 status、不动余额：已复核用户出问题仍可直接手动禁用。
func (r *userRepository) MarkUserReviewed(ctx context.Context, userID int64) error {
	result, err := clientFromContext(ctx, r.client).ExecContext(ctx, markUserReviewedSQL, userID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrUserNotFound
	}
	return nil
}

// refundIPBalancePenaltiesSQL 管理员复核放行时，把「IP 一致性风控扣减」加回余额。
//
// 只有真正被扣过、且尚未返还过的流水才进入 pending：没扣过（或已返还过）时
// pending 为空 → 不写返还流水、不动余额、返回 0，复核放行照常继续。
// 一条 CTE 完成「查未返还扣减 + 写返还流水 + 加余额」，全语句原子。
//
// 幂等：每条扣减流水对应固定的返还流水 code（RF-<原流水id>），靠唯一约束 +
// ON CONFLICT DO NOTHING 保证重复点复核、并发复核都只有第一次真正加钱。
// 余额用加法而非设回旧值，避免抹掉扣减之后发生的充值或消费。
// 返还流水用独立 type，避免被 SumPositiveBalanceByUser 算成「累计充值」。
// 抽成常量便于在无真库的单测里对 SQL 契约做断言。
const refundIPBalancePenaltiesSQL = `
WITH pending AS (
    SELECT rc.id, -rc.value AS amount
    FROM redeem_codes rc
    WHERE rc.used_by = $1
      AND rc.type = '` + service.AdjustmentTypeAdminBalance + `'
      AND rc.notes = '` + service.IPAbnormalityMessage + `'
      AND rc.value < 0
      AND EXISTS (SELECT 1 FROM users u WHERE u.id = $1 AND u.deleted_at IS NULL)
      AND NOT EXISTS (
          SELECT 1 FROM redeem_codes r
          WHERE r.code = '` + service.IPPenaltyRefundCodePrefix + `' || rc.id::text
      )
),
claimed AS (
    INSERT INTO redeem_codes (code, type, value, status, used_by, used_at, created_at, notes)
    SELECT '` + service.IPPenaltyRefundCodePrefix + `' || p.id::text,
           '` + service.IPPenaltyRefundType + `',
           p.amount,
           'used',
           $1,
           NOW(),
           NOW(),
           '` + service.IPPenaltyRefundNotePrefix + `' || p.id::text
    FROM pending p
    ON CONFLICT (code) DO NOTHING
    RETURNING value
),
total AS (
    SELECT COALESCE(SUM(value), 0) AS amount FROM claimed
),
updated AS (
    UPDATE users
    SET balance = balance + total.amount, updated_at = NOW()
    FROM total
    WHERE users.id = $1 AND users.deleted_at IS NULL AND total.amount > 0
    RETURNING total.amount AS amount
)
SELECT COALESCE((SELECT SUM(amount) FROM updated), 0)
`

// RefundIPBalancePenalties 实现 service.IPPenaltyRefundRepository：
// 返回实际加回余额的金额；没有待返还扣减时返回 0 且不做任何写入。
func (r *userRepository) RefundIPBalancePenalties(ctx context.Context, userID int64) (float64, error) {
	rows, err := clientFromContext(ctx, r.client).QueryContext(ctx, refundIPBalancePenaltiesSQL, userID)
	if err != nil {
		return 0, fmt.Errorf("refund ip balance penalties: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var amount float64
	if rows.Next() {
		if err := rows.Scan(&amount); err != nil {
			return 0, fmt.Errorf("scan ip penalty refund total: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return amount, nil
}

func (r *userRepository) BatchSetConcurrency(ctx context.Context, userIDs []int64, value int) (int, error) {
	if len(userIDs) == 0 {
		return 0, nil
	}
	if value < 0 {
		value = 0
	}
	res, err := r.sql.ExecContext(ctx,
		"UPDATE users SET concurrency = $1, updated_at = NOW() WHERE id = ANY($2) AND deleted_at IS NULL",
		value, pq.Array(userIDs))
	if err != nil {
		return 0, fmt.Errorf("batch set concurrency: %w", err)
	}
	affected, _ := res.RowsAffected()
	return int(affected), nil
}

func (r *userRepository) BatchAddConcurrency(ctx context.Context, userIDs []int64, delta int) (int, error) {
	if len(userIDs) == 0 {
		return 0, nil
	}
	res, err := r.sql.ExecContext(ctx,
		"UPDATE users SET concurrency = GREATEST(concurrency + $1, 0), updated_at = NOW() WHERE id = ANY($2) AND deleted_at IS NULL",
		delta, pq.Array(userIDs))
	if err != nil {
		return 0, fmt.Errorf("batch add concurrency: %w", err)
	}
	affected, _ := res.RowsAffected()
	return int(affected), nil
}

func (r *userRepository) BatchUpdateLimits(ctx context.Context, userIDs []int64, concurrency, rpmLimit *int) (int, error) {
	if len(userIDs) == 0 || (concurrency == nil && rpmLimit == nil) {
		return 0, nil
	}

	setClauses := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if concurrency != nil {
		value := max(*concurrency, 0)
		args = append(args, value)
		setClauses = append(setClauses, fmt.Sprintf("concurrency = $%d", len(args)))
	}
	if rpmLimit != nil {
		value := max(*rpmLimit, 0)
		args = append(args, value)
		setClauses = append(setClauses, fmt.Sprintf("rpm_limit = $%d", len(args)))
	}
	setClauses = append(setClauses, "updated_at = NOW()")
	args = append(args, pq.Array(userIDs))

	query := fmt.Sprintf(
		"UPDATE users SET %s WHERE id = ANY($%d) AND deleted_at IS NULL",
		strings.Join(setClauses, ", "),
		len(args),
	)
	res, err := r.sql.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("batch update user limits: %w", err)
	}
	affected, _ := res.RowsAffected()
	return int(affected), nil
}

func (r *userRepository) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	return r.client.User.Query().Where(userEmailLookupPredicate(email)).Exist(ctx)
}

// emailAliasCandidateLimit 限制一次别名查重最多取回的候选行数。探针都以去点后的
// 本地部分为前缀锚定（见 dotStrippedEmailExpr），正常收件箱的变体只有个位数；
// 上限只是兜底，避免公开未鉴权的注册/发码端点把大表整张读进内存。
const emailAliasCandidateLimit = 50

// ExistsByEmailAlias 见 service.UserRepository。软删除过滤沿用 ExistsByEmail 的默认行为。
func (r *userRepository) ExistsByEmailAlias(ctx context.Context, email string) (bool, error) {
	return existsByEmailAliasWithClient(ctx, clientFromContext(ctx, r.client), email)
}

func existsByEmailAliasWithClient(ctx context.Context, client *dbent.Client, email string) (bool, error) {
	_, exists, err := emailAliasOwnerIDWithClient(ctx, client, email, 0)
	return exists, err
}

func emailAliasOwnerIDWithClient(ctx context.Context, client *dbent.Client, email string, currentUserID int64) (int64, bool, error) {
	if client == nil {
		return 0, false, nil
	}
	probes := service.EmailAliasDedupProbes(email)
	if len(probes) == 0 {
		return 0, false, nil
	}

	preds := make([]predicate.User, 0, 2*len(probes))
	for _, probe := range probes {
		preds = append(preds,
			dotStrippedEmailEQ(probe.Local+"@"+probe.Domain),
			// "+后缀"的内容未知，只能按前缀匹配。
			dotStrippedEmailLike(escapeLikeWildcards(probe.Local)+"+%@"+escapeLikeWildcards(probe.Domain)),
		)
	}
	candidates, err := client.User.Query().
		Where(dbuser.Or(preds...)).
		Limit(emailAliasCandidateLimit).
		Select(dbuser.FieldID, dbuser.FieldEmail).
		All(ctx)
	if err != nil {
		return 0, false, err
	}

	// 探针会有过度匹配（点号只在 Gmail 家族无意义），最终判定必须回到完整归一化规则。
	// 返回“其他用户”优先于当前用户，避免历史重复数据让调用方误判为仅当前用户占用。
	identity := service.NormalizeEmailForAliasDedup(email)
	var selfID int64
	selfExists := false
	for _, candidate := range candidates {
		if service.NormalizeEmailForAliasDedup(candidate.Email) != identity {
			continue
		}
		if candidate.ID != 0 && candidate.ID != currentUserID {
			return candidate.ID, true, nil
		}
		if candidate.ID == currentUserID {
			selfID = candidate.ID
			selfExists = true
		}
	}
	return selfID, selfExists, nil
}

// UpdateEmailWithAliasGuard 在调用方事务内更新主邮箱与密码哈希。
//
// 邮箱换绑不能只依赖服务层前置查重：两个并发请求可能同时看到同一收件箱未被占用。
// 这里先按“字面邮箱 + 收件箱身份”加锁，复查是否已被其他用户占用，再执行写入；
// PostgreSQL 使用事务级 advisory lock 跨实例互斥，测试内存库则由进程内锁兜底。
func (r *userRepository) UpdateEmailWithAliasGuard(
	ctx context.Context,
	userID int64,
	email string,
	passwordHash string,
) error {
	if userID <= 0 {
		return service.ErrUserNotFound
	}
	if strings.TrimSpace(email) == "" || passwordHash == "" {
		return fmt.Errorf("email identity update requires email and password hash")
	}
	tx := dbent.TxFromContext(ctx)
	if tx == nil {
		return fmt.Errorf("email identity update requires a transaction")
	}
	client := tx.Client()

	releaseEmailLock, err := lockRepositoryScopedKeys(
		ctx,
		client,
		txAwareSQLExecutor(ctx, r.sql, r.client),
		normalizedEmailUniquenessLockKey(email),
		emailAliasUniquenessLockKey(email),
	)
	if err != nil {
		return err
	}
	defer releaseEmailLock()

	ownerID, exists, err := emailAliasOwnerIDWithClient(ctx, client, email, userID)
	if err != nil {
		return err
	}
	if exists && ownerID != userID {
		return service.ErrEmailExists
	}

	if _, err := client.User.UpdateOneID(userID).
		SetEmail(email).
		SetPasswordHash(passwordHash).
		Save(ctx); err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, service.ErrEmailExists)
	}
	return nil
}

// dotStrippedEmailExpr 渲染下面的表达式：去掉存量邮箱的大小写、首尾空白（与
// userEmailLookupPredicate 的精确匹配口径一致，历史数据存在带空白的行）以及全部点号。
//
//	REPLACE(LOWER(TRIM(email)), '.', '')
//
// 两侧都去点，因此一个域名探针即可同时覆盖 Gmail 点号变体与 FQDN 根点（user@gmail.com.）。
// migrations/190 为同一表达式建了索引。
func dotStrippedEmailExpr(b *entsql.Builder, s *entsql.Selector) *entsql.Builder {
	return b.WriteString("REPLACE(LOWER(TRIM(").
		Ident(s.C(dbuser.FieldEmail)).
		WriteString(")), '.', '')")
}

func dotStrippedEmailEQ(value string) predicate.User {
	return predicate.User(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			dotStrippedEmailExpr(b, s).WriteString(" = ").Arg(value)
		}))
	})
}

func dotStrippedEmailLike(pattern string) predicate.User {
	return predicate.User(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			dotStrippedEmailExpr(b, s).WriteString(" LIKE ").Arg(pattern).WriteString(` ESCAPE '\'`)
		}))
	})
}

// escapeLikeWildcards 转义 LIKE 元字符：本地部分合法可含 % 与 _，不转义会扩大匹配面。
var likeWildcardEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

func escapeLikeWildcards(value string) string {
	return likeWildcardEscaper.Replace(value)
}

func ensureNormalizedEmailAvailableWithClient(ctx context.Context, client *dbent.Client, userID int64, email string) error {
	client = clientFromContext(ctx, client)
	if client == nil {
		return nil
	}

	matches, err := client.User.Query().
		Where(userEmailLookupPredicate(email)).
		All(ctx)
	if err != nil {
		return err
	}
	for _, match := range matches {
		if match.ID != userID {
			return service.ErrEmailExists
		}
	}
	return nil
}

func userEmailLookupPredicate(email string) predicate.User {
	normalized := normalizeEmailLookupValue(email)
	if normalized == "" {
		return dbuser.EmailEQ(email)
	}
	return predicate.User(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			b.WriteString("LOWER(TRIM(").
				Ident(s.C(dbuser.FieldEmail)).
				WriteString(")) = ").
				Arg(normalized)
		}))
	})
}

func normalizeEmailLookupValue(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func normalizedEmailUniquenessLockKey(email string) string {
	normalized := normalizeEmailLookupValue(email)
	if normalized == "" {
		return ""
	}
	return "users:normalized-email:" + normalized
}

func registrationEmailDomainLockKey(domain string) string {
	domain = normalizeEmailDomain(domain)
	if domain == "" {
		return ""
	}
	return "users:registration-email-domain:" + domain
}

// registrationIPLockKey 按注册 IP 加锁，使同一 IP 的并发注册串行化。
func registrationIPLockKey(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return ""
	}
	return "users:registration-ip:" + ip
}

func countUsersByRegisterIPWithClient(ctx context.Context, client *dbent.Client, ip string, since time.Time) (int, error) {
	client = clientFromContext(ctx, client)
	ip = strings.TrimSpace(ip)
	if client == nil || ip == "" {
		return 0, nil
	}
	// 多带一个 register_ip <> '' 是给部分索引 idx_users_register_ip_created_at
	// (WHERE register_ip <> '') 留的证明依据：只有显式写出该谓词，PostgreSQL 才能在
	// 参数化查询的通用计划下推导出「可以走部分索引」，否则退回全表扫描。
	// 语义上无副作用——上层已保证 ip 非空，空 IP 永远不会等于真实 IP。
	query := client.User.Query().Where(dbuser.RegisterIPEQ(ip), dbuser.RegisterIPNEQ(""))
	if !since.IsZero() {
		query = query.Where(dbuser.CreatedAtGTE(since))
	}
	return query.Count(ctx)
}

func normalizeEmailDomain(domain string) string {
	return service.NormalizeRegistrationEmailDomain(domain)
}

func countUsersByEmailDomainWithClient(ctx context.Context, client *dbent.Client, domain string, since *time.Time) (int, error) {
	client = clientFromContext(ctx, client)
	domain = normalizeEmailDomain(domain)
	if client == nil || domain == "" {
		return 0, nil
	}
	query := client.User.Query().Where(userEmailDomainPredicate(domain))
	if since != nil {
		query = query.Where(dbuser.CreatedAtGTE(*since))
	}
	return query.Count(ctx)
}

func userEmailDomainPredicate(domain string) predicate.User {
	domain = normalizeEmailDomain(domain)
	escapedDomain := escapeLikeWildcards(domain)
	exactPattern := "%@" + escapedDomain
	subdomainPattern := "%@%." + escapedDomain
	return predicate.User(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			b.WriteString("(RTRIM(LOWER(TRIM(").
				Ident(s.C(dbuser.FieldEmail)).
				WriteString(")), '.') LIKE ").
				Arg(exactPattern).
				WriteString(` ESCAPE '\' OR RTRIM(LOWER(TRIM(`).
				Ident(s.C(dbuser.FieldEmail)).
				WriteString(")), '.') LIKE ").
				Arg(subdomainPattern).
				WriteString(` ESCAPE '\'`).
				WriteString(")")
		}))
	})
}

// emailAliasUniquenessLockKey 按收件箱身份（而非邮箱字面量）加锁，使同一收件箱的不同
// 别名变体在注册时互斥。
func emailAliasUniquenessLockKey(email string) string {
	identity := service.NormalizeEmailForAliasDedup(email)
	if identity == "" {
		return ""
	}
	return "users:email-alias-identity:" + identity
}

func (r *userRepository) AddGroupToAllowedGroups(ctx context.Context, userID int64, groupID int64) error {
	client := clientFromContext(ctx, r.client)
	err := client.UserAllowedGroup.Create().
		SetUserID(userID).
		SetGroupID(groupID).
		OnConflictColumns(userallowedgroup.FieldUserID, userallowedgroup.FieldGroupID).
		DoNothing().
		Exec(ctx)
	if isSQLNoRowsError(err) {
		return nil
	}
	return err
}

func (r *userRepository) RemoveGroupFromAllowedGroups(ctx context.Context, groupID int64) (int64, error) {
	// 仅操作 user_allowed_groups 联接表，legacy users.allowed_groups 列已弃用。
	affected, err := r.client.UserAllowedGroup.Delete().
		Where(userallowedgroup.GroupIDEQ(groupID)).
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	return int64(affected), nil
}

// RemoveGroupFromUserAllowedGroups 移除单个用户的指定分组权限
func (r *userRepository) RemoveGroupFromUserAllowedGroups(ctx context.Context, userID int64, groupID int64) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.UserAllowedGroup.Delete().
		Where(userallowedgroup.UserIDEQ(userID), userallowedgroup.GroupIDEQ(groupID)).
		Exec(ctx)
	return err
}

func (r *userRepository) GetFirstAdmin(ctx context.Context) (*service.User, error) {
	m, err := r.client.User.Query().
		Where(
			dbuser.RoleEQ(service.RoleAdmin),
			dbuser.StatusEQ(service.StatusActive),
		).
		Order(dbent.Asc(dbuser.FieldID)).
		First(ctx)
	if err != nil {
		return nil, translatePersistenceError(err, service.ErrUserNotFound, nil)
	}

	out := userEntityToService(m)
	groups, err := r.loadAllowedGroups(ctx, []int64{m.ID})
	if err != nil {
		return nil, err
	}
	if v, ok := groups[m.ID]; ok {
		out.AllowedGroups = v
	}
	return out, nil
}

func (r *userRepository) loadAllowedGroups(ctx context.Context, userIDs []int64) (map[int64][]int64, error) {
	out := make(map[int64][]int64, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}

	rows, err := r.client.UserAllowedGroup.Query().
		Where(userallowedgroup.UserIDIn(userIDs...)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	for i := range rows {
		out[rows[i].UserID] = append(out[rows[i].UserID], rows[i].GroupID)
	}

	for userID := range out {
		sort.Slice(out[userID], func(i, j int) bool { return out[userID][i] < out[userID][j] })
	}

	return out, nil
}

// syncUserAllowedGroupsWithClient 在 ent client/事务内同步用户允许分组：
// 仅操作 user_allowed_groups 联接表，legacy users.allowed_groups 列已弃用。
func (r *userRepository) syncUserAllowedGroupsWithClient(ctx context.Context, client *dbent.Client, userID int64, groupIDs []int64) error {
	if client == nil {
		return nil
	}

	existingRows, err := client.UserAllowedGroup.Query().
		Where(userallowedgroup.UserIDEQ(userID)).
		All(ctx)
	if err != nil {
		return err
	}

	desired := make(map[int64]struct{}, len(groupIDs))
	for _, id := range groupIDs {
		if id <= 0 {
			continue
		}
		desired[id] = struct{}{}
	}

	existing := make(map[int64]struct{}, len(existingRows))
	removed := make([]int64, 0)
	for _, row := range existingRows {
		existing[row.GroupID] = struct{}{}
		if _, keep := desired[row.GroupID]; !keep {
			removed = append(removed, row.GroupID)
		}
	}
	if len(removed) > 0 {
		if _, err := client.UserAllowedGroup.Delete().
			Where(userallowedgroup.UserIDEQ(userID), userallowedgroup.GroupIDIn(removed...)).
			Exec(ctx); err != nil {
			return err
		}
	}

	creates := make([]*dbent.UserAllowedGroupCreate, 0, len(desired))
	for groupID := range desired {
		if _, present := existing[groupID]; !present {
			creates = append(creates, client.UserAllowedGroup.Create().SetUserID(userID).SetGroupID(groupID))
		}
	}
	if len(creates) > 0 {
		if err := client.UserAllowedGroup.
			CreateBulk(creates...).
			OnConflictColumns(userallowedgroup.FieldUserID, userallowedgroup.FieldGroupID).
			DoNothing().
			Exec(ctx); err != nil {
			if isSQLNoRowsError(err) {
				return nil
			}
			return err
		}
	}

	return nil
}

func applyUserEntityToService(dst *service.User, src *dbent.User) {
	if dst == nil || src == nil {
		return
	}
	dst.ID = src.ID
	dst.SignupSource = src.SignupSource
	dst.RegisterIP = src.RegisterIP
	dst.RegisterCountry = src.RegisterCountry
	dst.LastLoginAt = src.LastLoginAt
	dst.LastActiveAt = src.LastActiveAt
	dst.CreatedAt = src.CreatedAt
	dst.UpdatedAt = src.UpdatedAt
}

func userSignupSourceOrDefault(signupSource string) string {
	switch strings.TrimSpace(strings.ToLower(signupSource)) {
	case "", "email":
		return "email"
	case "linuxdo", "wechat", "oidc", "dingtalk":
		return strings.TrimSpace(strings.ToLower(signupSource))
	default:
		return "email"
	}
}

// marshalExtraEmails serializes notify email entries to JSON for storage.
func marshalExtraEmails(entries []service.NotifyEmailEntry) string {
	return service.MarshalNotifyEmails(entries)
}

// UpdateTotpSecret 更新用户的 TOTP 加密密钥
func (r *userRepository) UpdateTotpSecret(ctx context.Context, userID int64, encryptedSecret *string) error {
	client := clientFromContext(ctx, r.client)
	update := client.User.UpdateOneID(userID)
	if encryptedSecret == nil {
		update = update.ClearTotpSecretEncrypted()
	} else {
		update = update.SetTotpSecretEncrypted(*encryptedSecret)
	}
	_, err := update.Save(ctx)
	if err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	return nil
}

// EnableTotp 启用用户的 TOTP 双因素认证
func (r *userRepository) EnableTotp(ctx context.Context, userID int64) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.User.UpdateOneID(userID).
		SetTotpEnabled(true).
		SetTotpEnabledAt(time.Now()).
		Save(ctx)
	if err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	return nil
}

// DisableTotp 禁用用户的 TOTP 双因素认证
func (r *userRepository) DisableTotp(ctx context.Context, userID int64) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.User.UpdateOneID(userID).
		SetTotpEnabled(false).
		ClearTotpEnabledAt().
		ClearTotpSecretEncrypted().
		Save(ctx)
	if err != nil {
		return translatePersistenceError(err, service.ErrUserNotFound, nil)
	}
	return nil
}
