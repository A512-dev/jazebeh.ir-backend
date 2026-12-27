package authorization

import (
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

func TestLineNumberAssignmentRoutePermissions(t *testing.T) {
	for _, tc := range []struct {
		method string
		path   string
	}{
		{method: "GET", path: "/api/v1/admin/line-number-assignments"},
		{method: "POST", path: "/api/v1/admin/line-number-assignments"},
		{method: "DELETE", path: "/api/v1/admin/line-number-assignments"},
		{method: "DELETE", path: "/api/v1/admin/line-number-assignments/42"},
	} {
		permission, ok := PermissionForRoute(tc.method, tc.path)
		if !ok || permission != PermissionLineNumberAssignment {
			t.Errorf("%s %s: permission=%q mapped=%t; want %q", tc.method, tc.path, permission, ok, PermissionLineNumberAssignment)
		}
		if permission == PermissionLineNumberWrite {
			t.Errorf("%s %s must not map to inventory write permission", tc.method, tc.path)
		}
	}
}

func TestLineNumberInventoryPermissionsUnchanged(t *testing.T) {
	for _, tc := range []struct {
		method string
		path   string
		want   PermissionKey
	}{
		{method: "GET", path: "/api/v1/admin/line-numbers", want: PermissionLineNumberRead},
		{method: "GET", path: "/api/v1/admin/line-numbers/11111111-1111-1111-1111-111111111111/revisions", want: PermissionLineNumberRead},
		{method: "POST", path: "/api/v1/admin/line-numbers", want: PermissionLineNumberWrite},
		{method: "PUT", path: "/api/v1/admin/line-numbers/price-factor", want: PermissionLineNumberWrite},
		{method: "GET", path: "/api/v1/admin/line-numbers/report", want: PermissionLineNumberReport},
	} {
		permission, ok := PermissionForRoute(tc.method, tc.path)
		if !ok || permission != tc.want {
			t.Errorf("%s %s: permission=%q mapped=%t; want %q", tc.method, tc.path, permission, ok, tc.want)
		}
	}
}

func TestLineNumberAssignmentPermissionGrantedToAllRoles(t *testing.T) {
	for _, role := range []Role{
		RoleSuperAdmin,
		RoleFinance,
		RoleSupport,
		RoleContent,
		RoleMediaUpload,
		RoleReadOnly,
	} {
		admin := &models.Admin{Roles: []string{string(role)}}
		if !HasPermission(admin, PermissionLineNumberAssignment) {
			t.Errorf("role %q should have %q", role, PermissionLineNumberAssignment)
		}
	}
	if HasPermission(&models.Admin{Roles: []string{string(RoleReadOnly)}}, PermissionLineNumberWrite) {
		t.Fatal("readonly role must not gain inventory write permission")
	}
	if HasPermission(&models.Admin{
		Roles:             []string{string(RoleSuperAdmin)},
		DeniedPermissions: []string{string(PermissionLineNumberAssignment)},
	}, PermissionLineNumberAssignment) {
		t.Fatal("explicit deny must override role grant for assignment permission")
	}
}
