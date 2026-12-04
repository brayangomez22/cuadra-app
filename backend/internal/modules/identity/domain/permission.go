package domain

import (
	"fmt"
	"regexp"
	"slices"
)

// Permission is an action a role may perform, named "<namespace>:<action>"
// (catalog:write, lots:manage). The core declares its own; each activable
// module declares its own when it is registered.
type Permission string

// Permissions of the core, checked by the HTTP middleware RequirePermission.
const (
	PermCatalogRead          Permission = "catalog:read"
	PermCatalogWrite         Permission = "catalog:write"
	PermCustomersRead        Permission = "customers:read"
	PermCustomersWrite       Permission = "customers:write"  // create and edit customers, also from the POS
	PermCustomersManage      Permission = "customers:manage" // the tenant's customer segments
	PermImportsRun           Permission = "imports:run"      // load the catalog and the stock from a file
	PermInventoryRead        Permission = "inventory:read"
	PermInventoryAdjust      Permission = "inventory:adjust"
	PermInventoryCount       Permission = "inventory:count"        // record what is counted in a stock count
	PermInventoryCountManage Permission = "inventory:count_manage" // start, review, approve or cancel stock counts
	PermInvoicingRead        Permission = "invoicing:read"         // electronic documents and their state
	PermInvoicingManage      Permission = "invoicing:manage"       // emission settings, numbering resolutions, manual retry
	PermInvoicingProvider    Permission = "invoicing:provider"     // the account and token at the technology provider (owner only)
	PermAuditRead            Permission = "audit:read"             // the audit log (owner only)
	PermAccountClose         Permission = "account:close"          // close the tenant's account, or cancel it (owner only)
	PermDataExport           Permission = "data:export"            // export all the tenant's data (owner only)
	PermPurchasesRead        Permission = "purchases:read"         // suppliers and purchases, with their costs
	PermReportsRead          Permission = "reports:read"           // the business reports and their exports
	PermPurchasesWrite       Permission = "purchases:write"        // create suppliers and register purchases
	PermReceivablesRead      Permission = "receivables:read"       // customers' credit, statements and aging
	PermReceivablesManage    Permission = "receivables:manage"     // set customers' credit limit and term
	PermReceivablesCollect   Permission = "receivables:collect"    // receive customers' payments
	PermReceivablesOverride  Permission = "receivables:override"   // authorize a sale over a customer's credit
	PermSalesCreate          Permission = "sales:create"
	PermSalesDiscount        Permission = "sales:discount" // discount without the tenant's limit
	PermSalesRead            Permission = "sales:read"
	PermSalesReadAll         Permission = "sales:read_all" // every user's sales; without it, only one's own
	PermSalesVoid            Permission = "sales:void"
	PermCashManage           Permission = "cash:manage" // see every cash session and close one another user left open
	PermUsersManage          Permission = "users:manage"
	PermTenantManage         Permission = "tenant:manage"
)

// permissionFormat is "<namespace>:<action>": lowercase letters, digits and
// underscores, each starting with a letter.
var permissionFormat = regexp.MustCompile(`^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$`)

// ParsePermission returns the permission named s. It checks the format
// only; whether the permission is registered is the PermissionMatrix's to
// say.
func ParsePermission(s string) (Permission, error) {
	if !permissionFormat.MatchString(s) {
		return "", fmt.Errorf("%w: %q", ErrInvalidPermission, s)
	}
	return Permission(s), nil
}

// Grant gives a permission to roles. Module is the activable module that
// declares it, or "" for the core. The owner gets every permission, so it
// need not be listed.
type Grant struct {
	Permission Permission
	Module     string
	Roles      []Role
}

// coreRoles is the core's role → permissions matrix, in the order the
// permissions are listed.
var coreRoles = []struct {
	role        Role
	permissions []Permission
}{
	{RoleAdmin, []Permission{
		PermCatalogRead, PermCatalogWrite, PermImportsRun,
		PermCustomersRead, PermCustomersWrite, PermCustomersManage,
		PermInventoryRead, PermInventoryAdjust, PermInventoryCount, PermInventoryCountManage,
		PermInvoicingRead, PermInvoicingManage,
		PermPurchasesRead, PermPurchasesWrite,
		PermReceivablesRead, PermReceivablesManage, PermReceivablesCollect, PermReceivablesOverride,
		PermSalesCreate, PermSalesDiscount, PermSalesRead, PermSalesReadAll, PermSalesVoid, PermCashManage,
		PermUsersManage, PermReportsRead,
	}},
	{RoleCashier, []Permission{
		PermCatalogRead,
		PermCustomersRead, PermCustomersWrite,
		PermInventoryRead, PermInventoryCount,
		PermInvoicingRead,
		PermReceivablesRead, PermReceivablesCollect,
		PermSalesCreate, PermSalesRead,
	}},
	{RoleWarehouse, []Permission{
		PermCatalogRead,
		PermCustomersRead,
		PermInventoryRead, PermInventoryAdjust, PermInventoryCount,
	}},
}

// corePermissions lists every core permission. A new one must be added here
// and, for roles other than the owner, to coreRoles.
var corePermissions = []Permission{
	PermCatalogRead,
	PermCatalogWrite,
	PermCustomersRead,
	PermCustomersWrite,
	PermCustomersManage,
	PermImportsRun,
	PermInventoryRead,
	PermInventoryAdjust,
	PermInventoryCount,
	PermInventoryCountManage,
	PermInvoicingRead,
	PermInvoicingManage,
	PermInvoicingProvider,
	PermPurchasesRead,
	PermPurchasesWrite,
	PermReportsRead,
	PermReceivablesRead,
	PermReceivablesManage,
	PermReceivablesCollect,
	PermReceivablesOverride,
	PermSalesCreate,
	PermSalesDiscount,
	PermSalesRead,
	PermSalesReadAll,
	PermSalesVoid,
	PermCashManage,
	PermUsersManage,
	PermTenantManage,
	PermAuditRead,
	PermAccountClose,
	PermDataExport,
}

// CoreGrants returns the core permissions, each with the roles other than
// the owner that get it.
func CoreGrants() []Grant {
	grants := make([]Grant, 0, len(corePermissions))
	for _, p := range corePermissions {
		g := Grant{Permission: p}
		for _, cr := range coreRoles {
			if slices.Contains(cr.permissions, p) {
				g.Roles = append(g.Roles, cr.role)
			}
		}
		grants = append(grants, g)
	}
	return grants
}

// PermissionMatrix is the role → permissions matrix of the core and the
// registered modules. It is built once, at startup, and never changes.
type PermissionMatrix struct {
	// grants keeps the registration order, which is the order of the lists.
	grants []Grant
	index  map[Permission]int
}

// NewPermissionMatrix builds the matrix from grants. It fails, so the API
// does not start, if a permission is malformed or registered twice, or if a
// grant names an unknown role.
func NewPermissionMatrix(grants []Grant) (*PermissionMatrix, error) {
	m := &PermissionMatrix{grants: make([]Grant, 0, len(grants)), index: make(map[Permission]int, len(grants))}
	for _, g := range grants {
		if _, err := ParsePermission(string(g.Permission)); err != nil {
			return nil, err
		}
		if _, dup := m.index[g.Permission]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicatePermission, g.Permission)
		}
		for _, r := range g.Roles {
			if !r.valid() {
				return nil, fmt.Errorf("%w: %q in permission %q", ErrInvalidRole, r, g.Permission)
			}
		}
		g.Roles = slices.Clone(g.Roles)
		m.index[g.Permission] = len(m.grants)
		m.grants = append(m.grants, g)
	}
	return m, nil
}

// Known reports whether p is registered.
func (m *PermissionMatrix) Known(p Permission) bool {
	_, ok := m.index[p]
	return ok
}

// Can reports whether r grants p. The owner gets every registered
// permission; an unknown role or permission grants nothing. Whether p's
// module is active is not checked here: its routes answer 404 when it is not.
func (m *PermissionMatrix) Can(r Role, p Permission) bool {
	i, ok := m.index[p]
	if !ok || !r.valid() {
		return false
	}
	return r == RoleOwner || slices.Contains(m.grants[i].Roles, r)
}

// Permissions returns what r grants: the core permissions and those of the
// active modules, in registration order.
func (m *PermissionMatrix) Permissions(r Role, activeModules []string) []Permission {
	var out []Permission
	for _, g := range m.grants {
		if g.Module != "" && !slices.Contains(activeModules, g.Module) {
			continue
		}
		if m.Can(r, g.Permission) {
			out = append(out, g.Permission)
		}
	}
	return out
}
