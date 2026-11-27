package identity

import (
	"net/http"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: authenticate (middleware), validate,
// delegate. Authorization lives in the service.
type handler struct{ s *Service }

const smallBody = 64 << 10

func fail(w http.ResponseWriter, r *http.Request, err error) { httpx.WriteError(w, r, err) }

// ------------------------------------------------------------ public

func (h handler) serverInfo(w http.ResponseWriter, r *http.Request) {
	info, err := h.s.ServerInfo(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, info)
}

func (h handler) setup(w http.ResponseWriter, r *http.Request) {
	var in SetupInput
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	u, err := h.s.Setup(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.Created(w, u)
}

func (h handler) login(w http.ResponseWriter, r *http.Request) {
	var in LoginInput
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	iss, err := h.s.passwordLogin(r, in)
	if err != nil {
		if httpx.AsError(err).Status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "60")
		}
		fail(w, r, err)
		return
	}
	httpx.OK(w, h.s.finishLogin(w, iss))
}

func (h handler) oidcLogin(w http.ResponseWriter, r *http.Request) {
	target, err := h.s.OIDCLoginURL(w, r)
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

func (h handler) oidcCallback(w http.ResponseWriter, r *http.Request) {
	target := h.s.OIDCCallback(w, r)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

func (h handler) resetRequest(w http.ResponseWriter, r *http.Request) {
	var in ResetRequest
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	if err := h.s.RequestPasswordReset(r.Context(), in.Email); err != nil {
		h.s.log.Warn("identity: password reset request failed", "err", err)
	}
	httpx.JSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

func (h handler) resetUpdate(w http.ResponseWriter, r *http.Request) {
	var in ResetUpdate
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	if err := h.s.CompletePasswordReset(r.Context(), in.Token, in.Password); err != nil {
		fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h handler) register(w http.ResponseWriter, r *http.Request) {
	var in RegisterInput
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	u, err := h.s.Register(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.Created(w, u)
}

// ------------------------------------------------------------ session & account

func (h handler) getSession(w http.ResponseWriter, r *http.Request) {
	info, err := h.s.CurrentSession(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, info)
}

func (h handler) logout(w http.ResponseWriter, r *http.Request) {
	if err := h.s.Logout(w, r); err != nil {
		fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h handler) getAccount(w http.ResponseWriter, r *http.Request) {
	u, err := h.s.GetAccount(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, u)
}

func (h handler) updateAccount(w http.ResponseWriter, r *http.Request) {
	var in AccountInput
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	u, err := h.s.UpdateAccount(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, u)
}

func (h handler) changePassword(w http.ResponseWriter, r *http.Request) {
	var in PasswordChange
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	iss, err := h.s.ChangePassword(r, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, h.s.finishLogin(w, iss))
}

func (h handler) generateTOTP(w http.ResponseWriter, r *http.Request) {
	setup, err := h.s.GenerateTOTP(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, setup)
}

func (h handler) enableTOTP(w http.ResponseWriter, r *http.Request) {
	var in TOTPCode
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	iss, err := h.s.EnableTOTP(r, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, h.s.finishLogin(w, iss))
}

func (h handler) disableTOTP(w http.ResponseWriter, r *http.Request) {
	var in TOTPCode
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	if err := h.s.DisableTOTP(r.Context(), in); err != nil {
		fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h handler) listTokens(w http.ResponseWriter, r *http.Request) {
	ks, err := h.s.ListTokens(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(ks, ""))
}

func (h handler) createToken(w http.ResponseWriter, r *http.Request) {
	var in TokenInput
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	k, err := h.s.CreateToken(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.Created(w, k)
}

func (h handler) revokeToken(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.s.RevokeToken(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h handler) listSessions(w http.ResponseWriter, r *http.Request) {
	ss, err := h.s.ListSessions(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(ss, ""))
}

func (h handler) revokeSession(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.s.RevokeSession(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	if p, ok := auth.FromContext(r.Context()); ok && p.SessionID == id.String() {
		h.s.clearSessionCookie(w)
	}
	httpx.NoContent(w)
}

// ------------------------------------------------------------ users

func (h handler) listUsers(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		fail(w, r, err)
		return
	}
	items, next, err := h.s.ListUsers(r.Context(), r.URL.Query().Get("q"), page)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) userDefaults(w http.ResponseWriter, r *http.Request) {
	d, err := h.s.UserDefaults(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, d)
}

func (h handler) getUser(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		fail(w, r, err)
		return
	}
	u, err := h.s.GetUser(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, u)
}

func (h handler) createUser(w http.ResponseWriter, r *http.Request) {
	var in UserInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		fail(w, r, err)
		return
	}
	u, err := h.s.CreateUser(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.Created(w, u)
}

func (h handler) updateUser(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in UserInput
	if err := httpx.Decode(w, r, &in, 0); err != nil {
		fail(w, r, err)
		return
	}
	u, err := h.s.UpdateUser(r.Context(), id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, u)
}

func (h handler) resetUserTOTP(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.s.ResetUserTOTP(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h handler) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.s.DeleteUser(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// ------------------------------------------------------------ tenants

func (h handler) listTenants(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		fail(w, r, err)
		return
	}
	items, next, err := h.s.ListTenants(r.Context(), r.URL.Query().Get("q"), page)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) getTenant(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		fail(w, r, err)
		return
	}
	t, err := h.s.GetTenant(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, t)
}

func (h handler) createTenant(w http.ResponseWriter, r *http.Request) {
	var in TenantInput
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	t, err := h.s.CreateTenant(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.Created(w, t)
}

func (h handler) updateTenant(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in TenantInput
	if err := httpx.Decode(w, r, &in, smallBody); err != nil {
		fail(w, r, err)
		return
	}
	t, err := h.s.UpdateTenant(r.Context(), id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, t)
}

func (h handler) deleteTenant(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.s.DeleteTenant(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// ------------------------------------------------------------ permissions

func (h handler) listPermissions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var items []Link
	var err error
	switch {
	case q.Get("ownerId") != "":
		owner, perr := uuid.Parse(q.Get("ownerId"))
		if perr != nil {
			fail(w, r, httpx.Invalid("ownerId", "must be a UUID"))
			return
		}
		items, err = h.s.ListPermissions(r.Context(), auth.ObjectType(q.Get("ownerType")), owner, auth.ObjectType(q.Get("propertyType")))
	case q.Get("propertyId") != "":
		property, perr := uuid.Parse(q.Get("propertyId"))
		if perr != nil {
			fail(w, r, httpx.Invalid("propertyId", "must be a UUID"))
			return
		}
		items, err = h.s.ListPermissionOwners(r.Context(), auth.ObjectType(q.Get("propertyType")), property, auth.ObjectType(q.Get("ownerType")))
	default:
		fail(w, r, httpx.Invalid("ownerId", "ownerId or propertyId required"))
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, ""))
}

func (h handler) changePermission(add bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var l Link
		if err := httpx.Decode(w, r, &l, smallBody); err != nil {
			fail(w, r, err)
			return
		}
		if err := h.s.ChangePermissions(r.Context(), []Link{l}, add); err != nil {
			fail(w, r, err)
			return
		}
		httpx.NoContent(w)
	}
}

func (h handler) changePermissionsBulk(add bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var ls []Link
		if err := httpx.Decode(w, r, &ls, 0); err != nil {
			fail(w, r, err)
			return
		}
		if err := h.s.ChangePermissions(r.Context(), ls, add); err != nil {
			fail(w, r, err)
			return
		}
		httpx.NoContent(w)
	}
}
