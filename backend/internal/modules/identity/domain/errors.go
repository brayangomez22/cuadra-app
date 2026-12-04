package domain

import (
	"errors"

	"github.com/brayangomez22/cuadra-app/backend/internal/kernel/taxid"
)

// Domain errors of the identity module. The HTTP adapter maps them to status codes.
var (
	ErrInvalidEmail          = errors.New("identity: invalid email")
	ErrInvalidNIT            = taxid.ErrInvalidNIT
	ErrInvalidNITCheckDigit  = taxid.ErrInvalidNITCheckDigit
	ErrInvalidRole           = errors.New("identity: invalid role")
	ErrInvalidPermission     = errors.New("identity: invalid permission")
	ErrDuplicatePermission   = errors.New("identity: permission registered twice")
	ErrInvalidTenantName     = errors.New("identity: invalid tenant name")
	ErrInvalidTenantID       = errors.New("identity: invalid tenant id")
	ErrInvalidTenantStatus   = errors.New("identity: invalid tenant status")
	ErrInvalidDefaultTaxRate = errors.New("identity: invalid default tax rate")
	// ErrInvalidTenantAddress reports an address or city longer than its
	// limit or with line breaks.
	ErrInvalidTenantAddress = errors.New("identity: invalid tenant address")
	ErrInvalidTenantPhone   = errors.New("identity: invalid tenant phone")
	// ErrInvalidMunicipality reports a municipality code that is not five
	// digits or not in the DANE catalog.
	ErrInvalidMunicipality = errors.New("identity: invalid municipality")
	ErrInvalidUserID       = errors.New("identity: invalid user id")
	ErrInvalidUserName     = errors.New("identity: invalid user name")
	ErrPasswordTooShort    = errors.New("identity: password too short")
	ErrPasswordTooLong     = errors.New("identity: password too long")
	// ErrPasswordTooCommon is a password of the list of the most used ones,
	// the first ones an attacker tries (OWASP ASVS 2.1.7).
	ErrPasswordTooCommon = errors.New("identity: password too common")
	ErrEmptyPasswordHash = errors.New("identity: empty password hash")
	ErrTenantNotFound    = errors.New("identity: tenant not found")
	// ErrNotDemoTenant reports a purge of a tenant that is not a demo one:
	// only demonstration tenants can be deleted.
	ErrNotDemoTenant = errors.New("identity: not a demo tenant")
	ErrUserNotFound  = errors.New("identity: user not found")
	ErrEmailTaken    = errors.New("identity: email already registered in the tenant")
	// ErrUnknownBusinessTemplate reports a business template that does not
	// exist or is not a well-formed ID.
	ErrUnknownBusinessTemplate = errors.New("identity: unknown business template")

	ErrInvalidCredentials      = errors.New("identity: invalid credentials")
	ErrTenantSuspended         = errors.New("identity: tenant suspended")
	ErrTenantSelectionRequired = errors.New("identity: credentials match several tenants")
	ErrTooManyAttempts         = errors.New("identity: too many login attempts")
	// ErrNotAuthorized means valid credentials of a user whose role may not
	// authorize the action.
	ErrNotAuthorized        = errors.New("identity: the user may not authorize the action")
	ErrInvalidRefreshToken  = errors.New("identity: invalid refresh token")
	ErrRefreshTokenNotFound = errors.New("identity: refresh token not found")
	ErrRefreshTokenExpired  = errors.New("identity: refresh token expired")
	ErrRefreshTokenReused   = errors.New("identity: refresh token reused")
	// ErrOwnerOnly means an action on the owner role (assigning it, or
	// changing, deactivating or resetting an owner) by someone who is not
	// an owner.
	ErrOwnerOnly = errors.New("identity: only an owner may manage owners")
	// ErrLastOwner means the change would leave the tenant without an
	// active owner.
	ErrLastOwner = errors.New("identity: the tenant needs an active owner")
	// ErrSelfDeactivation means a user tried to deactivate themselves.
	ErrSelfDeactivation = errors.New("identity: a user cannot deactivate themselves")
	// ErrInvalidLink is a link token (invitation or password reset) that is
	// malformed; ErrLinkNotFound, a well-formed one nobody issued.
	ErrInvalidLink  = errors.New("identity: invalid link")
	ErrLinkNotFound = errors.New("identity: link not found")
	// ErrLinkExpired and ErrLinkUsed: the link was issued but cannot be
	// used anymore (it expired, or it was used or revoked).
	ErrLinkExpired        = errors.New("identity: link expired")
	ErrLinkUsed           = errors.New("identity: link already used or revoked")
	ErrInvitationNotFound = errors.New("identity: invitation not found")
	ErrWrongPassword      = errors.New("identity: wrong current password")
	// ErrDemoUnavailable means there is no demo to enter: it is off, the
	// business template has none or it has no active user of the role.
	ErrDemoUnavailable = errors.New("identity: demo unavailable")
)

// Errors of the account closure.
var (
	// ErrClosureConfirmation: the name typed to confirm is not the tenant's.
	ErrClosureConfirmation = errors.New("identity: the closure confirmation does not match the tenant's name")
	// ErrDemoTenantClosure: a demonstration tenant cannot be closed.
	ErrDemoTenantClosure = errors.New("identity: a demo tenant cannot be closed")
	// ErrAlreadyClosing: the tenant's closure was already requested.
	ErrAlreadyClosing = errors.New("identity: the tenant is already closing")
	// ErrClosureOwnerOnly: only the tenant's owner may close the account.
	ErrClosureOwnerOnly = errors.New("identity: only the owner may close the account")
	// ErrNotClosing: the tenant has no closure to cancel.
	ErrNotClosing = errors.New("identity: the tenant is not closing")
)
