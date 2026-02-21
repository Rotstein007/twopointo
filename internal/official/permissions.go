package official

import (
	"math/big"

	perm "github.com/twopointo/server/internal/permissions"
)

// checkPerm returns true if effective permissions satisfy required,
// respecting the ADMINISTRATOR shortcut (bit 3 = full bypass).
func checkPerm(effective, required *big.Int) bool {
	if perm.IsAdministrator(effective) {
		return true
	}
	return perm.HasAll(effective, required)
}

// parsePermBitfield parses a decimal string as a *big.Int.
// Returns zero on empty or invalid input.
func parsePermBitfield(s string) *big.Int {
	v := new(big.Int)
	if s != "" {
		v.SetString(s, 10) //nolint:errcheck — SetString returns (Int, bool); zero on failure is safe
	}
	return v
}

// Default role permissions (string-serialized BigInt, decimal).

// defaultOwnerPerms grants all permissions (ADMINISTRATOR included).
var defaultOwnerPerms = perm.ALL.String()

// defaultAdminPerms grants everything except ADMINISTRATOR.
var defaultAdminPerms = new(big.Int).AndNot(perm.ALL, perm.ADMINISTRATOR).String()

// defaultMemberPerms is a basic set suitable for regular server members.
var defaultMemberPerms = func() string {
	p := new(big.Int)
	p.Or(p, perm.VIEW_CHANNEL)
	p.Or(p, perm.SEND_MESSAGES)
	p.Or(p, perm.READ_MESSAGE_HISTORY)
	p.Or(p, perm.ADD_REACTIONS)
	p.Or(p, perm.EMBED_LINKS)
	p.Or(p, perm.ATTACH_FILES)
	p.Or(p, perm.USE_APPLICATION_COMMANDS)
	p.Or(p, perm.CHANGE_NICKNAME)
	return p.String()
}()
