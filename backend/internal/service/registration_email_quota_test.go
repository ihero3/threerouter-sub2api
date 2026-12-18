package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// white list only gates whether registration is allowed; it must not exempt the
// domain quota. This is the contract that closes the "outlook.com whitelist =
// unlimited registrations" bypass.
func TestRegistrationEmailQuotaAppliesToWhitelistedDomain(t *testing.T) {
	whitelist := []string{"@outlook.com", "@gmail.com"}

	require.True(t, IsRegistrationEmailSuffixAllowed("user@outlook.com", whitelist))
	require.True(t, IsRegistrationEmailSuffixLimited("user@outlook.com", whitelist))
	require.True(t, IsRegistrationEmailSuffixLimited("user@gmail.com", whitelist))
	require.False(t, IsRegistrationEmailSuffixLimited("user@oidc-connect.invalid", whitelist))
}
