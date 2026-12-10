package service

import "testing"

// 这些测试锁定「邀请风险提示邮件只在新证据出现时才发」的口径。
// 曾经的问题：每 30 天首用门控过期后，下划线邮箱格式这类长期特征会重新命中，
// 于是同一账号被反复发同样的邮件；同时调用方只按 score 去重会广播误报。

// TestIsNewInviteRiskHit_OnlyNewEvidence 覆盖「哪些原因算本次新命中」。
func TestIsNewInviteRiskHit_OnlyNewEvidence(t *testing.T) {
	cases := []struct {
		reason string
		want   bool
		why    string
	}{
		{AffiliateRiskReasonInviteBurst24h, true, "24h 邀请爆发属于新证据"},
		{AffiliateRiskReasonChainDepth, true, "链深属于新证据"},
		{AffiliateRiskReasonChainContagion, true, "链路传染属于新证据"},
		{AffiliateRiskReasonDisposableEmail, false, "一次性邮箱不在发信规则集合内"},
		{AffiliateRiskReasonEmailAliasStuffing, false, "别名填充不在发信规则集合内"},
		{AffiliateRiskReasonChainDepth + ":old", false, "未知后缀不得命中"},
		{AffiliateRiskReasonFirstUsePrefix + AffiliateRiskReasonInviteBurst24h, false, "首用评估写入的长期特征不重复提醒"},
		{AffiliateRiskReasonFirstUsePrefix + AffiliateRiskReasonChainDepth, false, "首用链深同样不重复提醒"},
		{"", false, "空原因不得命中"},
	}
	for _, c := range cases {
		if got := isNewInviteRiskHit(c.reason); got != c.want {
			t.Fatalf("isNewInviteRiskHit(%q) = %v, want %v (%s)", c.reason, got, c.want, c.why)
		}
	}
}

// TestInviteRiskEmailBody_BilingualAndActionable 覆盖邮件文案契约：
// 英文在前、中文在后，且必须包含「继续邀请会被复核禁用」「提工单解封」两个关键承诺。
func TestInviteRiskEmailBody_BilingualAndActionable(t *testing.T) {
	body := AffiliateInviteRiskEmailBody
	if AffiliateInviteRiskEmailSubject == "" {
		t.Fatal("subject must not be empty")
	}
	enIdx := indexOf(body, "Security Notice: Suspicious Invitation Behavior")
	zhIdx := indexOf(body, "安全提醒：检测到异常邀请行为")
	if enIdx < 0 || zhIdx < 0 {
		t.Fatal("body must contain both English and Chinese titles")
	}
	if enIdx > zhIdx {
		t.Fatal("English must come before Chinese (default language is English)")
	}
	for _, want := range []string{"permanently disabled", "submit a ticket", "永久禁用", "提交工单"} {
		if indexOf(body, want) < 0 {
			t.Fatalf("body missing key commitment %q", want)
		}
	}
}

// TestClusterRiskEmailBody_SeparateFromInvite 锁定团伙关联文案与邀请行为文案的边界。
// 用户 2242195115@qq.com 的工单证明：共用代理/VPN 出口被关联的用户从未邀请过任何人，
// 如果用「邀请行为异常」标题，用户完全对不上号、只能提工单。
func TestClusterRiskEmailBody_SeparateFromInvite(t *testing.T) {
	if AffiliateClusterRiskEmailSubject == "" {
		t.Fatal("cluster subject must not be empty")
	}
	if AffiliateClusterRiskEmailSubject == AffiliateInviteRiskEmailSubject {
		t.Fatal("cluster subject must differ from invite subject")
	}
	body := AffiliateClusterRiskEmailBody
	enIdx := indexOf(body, "Security Notice: Linked Account Cluster Detected")
	zhIdx := indexOf(body, "安全提醒：检测到关联账号集群")
	if enIdx < 0 || zhIdx < 0 {
		t.Fatal("cluster body must contain both English and Chinese titles")
	}
	if enIdx > zhIdx {
		t.Fatal("English must come before Chinese")
	}
	for _, want := range []string{
		"does NOT mean you sent any invitations",
		"proxy, VPN",
		"submitting a support ticket",
		"并不表示您发送过任何邀请或推广链接",
		"提交工单",
	} {
		if indexOf(body, want) < 0 {
			t.Fatalf("cluster body missing key explanation %q", want)
		}
	}
	// 绝不能复用邀请场景的误导标题。
	if indexOf(body, "Suspicious Invitation Behavior") >= 0 {
		t.Fatal("cluster body must not reuse invite-behavior wording")
	}
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
