package web

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

// Account API token management pages (UX-002, API-066).
// Pages hold no business rules; they translate HTTP forms into service calls.

const (
	defaultTokenExpiryDays = 90
	minTokenExpiryDays     = 1
	maxTokenExpiryDays     = 365
)

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /account/tokens", s.auth(s.tokensPage))
		s.mux.HandleFunc("POST /account/tokens", s.auth(s.tokensCreate))
		s.mux.HandleFunc("POST /account/tokens/{id}/revoke", s.auth(s.tokensRevoke))
	})
}

type tokenRow struct {
	ID         string
	Name       string
	Scopes     string
	Network    string
	Status     string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	ExpiresAt  *time.Time
	RevokedAt  *time.Time
	Active     bool
}

type tokensPageData struct {
	Tokens       []tokenRow
	Networks     []option
	ReadChecked  bool
	WriteChecked bool
}

type tokenCreatedData struct {
	Token     string
	Name      string
	Scopes    string
	Network   string
	CreatedAt time.Time
	ExpiresAt *time.Time
}

func formatTokenScopes(scopes []domain.Scope) string {
	parts := make([]string, 0, len(scopes))
	for _, sc := range scopes {
		switch sc {
		case domain.ScopeRead:
			parts = append(parts, messages.Text("tokens.scope.read"))
		case domain.ScopeWrite:
			parts = append(parts, messages.Text("tokens.scope.write"))
		}
	}
	return strings.Join(parts, ", ")
}

func (s *server) callerNetworks(r *http.Request, a domain.Actor) ([]option, map[string]string, error) {
	mems, err := s.svc.MyMemberships(r.Context(), a)
	if err != nil {
		return nil, nil, err
	}
	opts := []option{{Value: "", Label: messages.Text("tokens.network.all")}}
	labels := make(map[string]string, len(mems))
	for _, m := range mems {
		n, err := s.svc.GetNetwork(r.Context(), a, m.NetworkID)
		if err != nil {
			continue
		}
		lbl := fmt.Sprintf("%s (%s)", n.Name, n.Slug)
		labels[n.ID] = lbl
		opts = append(opts, option{Value: n.ID, Label: lbl})
	}
	return opts, labels, nil
}

func (s *server) renderTokens(w http.ResponseWriter, r *http.Request, c *rc, status int, p *page, readChecked, writeChecked bool, netOpts []option, netLabels map[string]string) {
	rows, err := s.svc.ListAPITokens(r.Context(), c.actor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if netOpts == nil {
		netOpts, netLabels, err = s.callerNetworks(r, c.actor)
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	now := s.opts.Clock.Now()
	list := make([]tokenRow, 0, len(rows))
	for _, t := range rows {
		netLabel := messages.Text("tokens.network.all")
		if t.NetworkID != "" {
			if lbl, ok := netLabels[t.NetworkID]; ok {
				netLabel = lbl
			} else {
				netLabel = t.NetworkID
			}
		}
		var st string
		active := false
		switch {
		case t.RevokedAt != nil:
			st = messages.Text("tokens.status.revoked")
		case t.ExpiresAt != nil && !now.Before(*t.ExpiresAt):
			st = messages.Text("tokens.status.expired")
		default:
			st = messages.Text("tokens.status.active")
			active = true
		}
		list = append(list, tokenRow{
			ID:         t.ID,
			Name:       t.Name,
			Scopes:     formatTokenScopes(t.Scopes),
			Network:    netLabel,
			Status:     st,
			CreatedAt:  t.CreatedAt,
			LastUsedAt: t.LastUsedAt,
			ExpiresAt:  t.ExpiresAt,
			RevokedAt:  t.RevokedAt,
			Active:     active,
		})
	}
	p.Title = messages.Text("tokens.title")
	p.D = &tokensPageData{
		Tokens:       list,
		Networks:     netOpts,
		ReadChecked:  readChecked,
		WriteChecked: writeChecked,
	}
	s.render(w, r, c, "tokens", status, p)
}

func (s *server) tokensPage(w http.ResponseWriter, r *http.Request, c *rc) {
	p := &page{V: map[string]string{"expires_days": strconv.Itoa(defaultTokenExpiryDays)}}
	s.renderTokens(w, r, c, http.StatusOK, p, true, false, nil, nil)
}

func (s *server) tokensCreate(w http.ResponseWriter, r *http.Request, c *rc) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	networkID := strings.TrimSpace(r.PostFormValue("network_id"))
	expiresRaw := strings.TrimSpace(r.PostFormValue("expires_days"))
	rawScopes := r.PostForm["scopes"]

	var (
		scopes       []domain.Scope
		readChecked  bool
		writeChecked bool
		badScope     bool
		errs         []fieldErr
	)
	for _, sc := range rawScopes {
		switch domain.Scope(sc) {
		case domain.ScopeRead:
			if !readChecked {
				readChecked = true
				scopes = append(scopes, domain.ScopeRead)
			}
		case domain.ScopeWrite:
			if !writeChecked {
				writeChecked = true
				scopes = append(scopes, domain.ScopeWrite)
			}
		default:
			badScope = true
		}
	}

	if name == "" || len(name) > 80 {
		errs = append(errs, fieldErr{"name", messages.Text("tokens.err.name")})
	}
	switch {
	case badScope:
		errs = append(errs, fieldErr{"scopes", messages.Text("tokens.err.scopes_invalid")})
	case len(scopes) == 0:
		errs = append(errs, fieldErr{"scopes", messages.Text("tokens.err.scopes_required")})
	}

	days, err := strconv.Atoi(expiresRaw)
	if err != nil || days < minTokenExpiryDays || days > maxTokenExpiryDays {
		errs = append(errs, fieldErr{"expires_days", messages.Text("tokens.err.expires_days")})
	}

	var netOpts []option
	var netLabels map[string]string
	if networkID != "" {
		if !domain.ValidRecordID(networkID) {
			errs = append(errs, fieldErr{"network_id", messages.Text("tokens.err.network")})
		} else {
			netOpts, netLabels, err = s.callerNetworks(r, c.actor)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if _, member := netLabels[networkID]; !member {
				errs = append(errs, fieldErr{"network_id", messages.Text("tokens.err.network")})
			}
		}
	}

	vals := map[string]string{
		"name":         r.PostFormValue("name"),
		"network_id":   networkID,
		"expires_days": expiresRaw,
	}
	if len(errs) > 0 {
		s.renderTokens(w, r, c, http.StatusUnprocessableEntity, &page{
			Summary: messages.Text("tokens.err.summary"),
			Errors:  errs,
			V:       vals,
		}, readChecked, writeChecked, netOpts, netLabels)
		return
	}

	exp := s.opts.Clock.Now().Add(time.Duration(days) * 24 * time.Hour)
	raw, tok, err := s.svc.CreateAPIToken(r.Context(), c.actor, service.TokenInput{
		Name:      name,
		Scopes:    scopes,
		NetworkID: networkID,
		ExpiresAt: &exp,
	})
	if err != nil {
		if domain.CodeOf(err) == domain.CodeNotFound {
			s.renderTokens(w, r, c, http.StatusUnprocessableEntity, &page{
				Summary: messages.Text("tokens.err.summary"),
				Errors:  []fieldErr{{"network_id", messages.Text("tokens.err.network")}},
				V:       vals,
			}, readChecked, writeChecked, netOpts, netLabels)
			return
		}
		if sum, fe, ok := c.refuse(err); ok {
			for i := range fe {
				if fe[i].Field == "expires_at" {
					fe[i].Field = "expires_days"
				}
			}
			s.renderTokens(w, r, c, http.StatusUnprocessableEntity, &page{
				Summary: sum,
				Errors:  fe,
				V:       vals,
			}, readChecked, writeChecked, netOpts, netLabels)
			return
		}
		s.fail(w, r, err)
		return
	}

	netLabel := messages.Text("tokens.network.all")
	if tok.NetworkID != "" {
		if lbl, ok := netLabels[tok.NetworkID]; ok {
			netLabel = lbl
		} else {
			netLabel = tok.NetworkID
		}
	}
	s.render(w, r, c, "token_created", http.StatusOK, &page{
		Title: messages.Text("tokens.created.title"),
		D: &tokenCreatedData{
			Token:     raw,
			Name:      tok.Name,
			Scopes:    formatTokenScopes(tok.Scopes),
			Network:   netLabel,
			CreatedAt: tok.CreatedAt,
			ExpiresAt: tok.ExpiresAt,
		},
	})
}

func (s *server) tokensRevoke(w http.ResponseWriter, r *http.Request, c *rc) {
	id := r.PathValue("id")
	if !domain.ValidRecordID(id) {
		s.renderError(w, r, http.StatusNotFound)
		return
	}
	if err := s.svc.RevokeAPIToken(r.Context(), c.actor, id); err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("tokens.flash.revoked"))
	http.Redirect(w, r, "/account/tokens", http.StatusSeeOther)
}
