package oidc

import (
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestResolveRoleFromMappings(t *testing.T) {
	mappings := []store.OIDCRoleMapping{
		{GroupName: "uniflot:chat", Role: store.RoleChat},
		{GroupName: "uniflot:ops", Role: store.RoleOperator},
		{GroupName: "uniflot:admins", Role: store.RoleAdmin},
	}
	role := ResolveRoleFromMappings([]string{"other", "uniflot:ops"}, store.RoleChat, mappings)
	if role != store.RoleOperator {
		t.Fatalf("want operator got %s", role)
	}
	role = ResolveRoleFromMappings([]string{"uniflot:chat", "uniflot:admins"}, store.RoleChat, mappings)
	if role != store.RoleAdmin {
		t.Fatalf("want admin got %s", role)
	}
	role = ResolveRoleFromMappings(nil, store.RoleOperator, mappings)
	if role != store.RoleOperator {
		t.Fatalf("want claimed role got %s", role)
	}
}
