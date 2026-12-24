package web

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web/messages"
)

func (s *server) tradeRoutes() {
	s.mux.HandleFunc("GET /n/{slug}/trades", s.netH(s.trades))
	s.mux.HandleFunc("GET /n/{slug}/trades/new", s.netH(s.proposeForm))
	s.mux.HandleFunc("POST /n/{slug}/trades/new", s.netH(s.proposePost))
	s.mux.HandleFunc("GET /n/{slug}/trades/{id}", s.netH(s.tradeDetail))
	s.mux.HandleFunc("GET /n/{slug}/trades/{id}/{action}", s.netH(s.tradeActionForm))
	s.mux.HandleFunc("POST /n/{slug}/trades/{id}/{action}", s.netH(s.tradeActionPost))
}

type option struct{ Value, Label string }

type tradesData struct {
	Needs, Waiting, Past []txRow
	Filter               string
	Next                 string
}

func (s *server) trades(w http.ResponseWriter, r *http.Request, c *rc) {
	const pageSize = 50
	f := r.URL.Query().Get("status")
	var st []domain.TxStatus
	for _, x := range domain.AllTxStatuses {
		if string(x) == f && x != domain.TxAccepted {
			st = []domain.TxStatus{x}
		}
	}
	pending, err := c.allPending()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	txs, err := s.svc.ListTransactions(r.Context(), c.actor, c.netID(), st, service.Page{AfterID: r.URL.Query().Get("after"), Limit: pageSize + 1})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	n := c.memberNames()
	d := &tradesData{Filter: f}
	for _, t := range pending {
		if t.Kind != domain.KindTrade {
			continue
		}
		row := c.row(t, n)
		if row.Needs {
			d.Needs = append(d.Needs, row)
		} else {
			d.Waiting = append(d.Waiting, row)
		}
	}
	if len(txs) > pageSize {
		d.Next = txs[pageSize-1].ID
		txs = txs[:pageSize]
	}
	for _, t := range txs {
		if t.Kind != domain.KindTrade {
			continue
		}
		row := c.row(t, n)
		if row.Pending {
			continue
		}
		d.Past = append(d.Past, row)
	}
	s.render(w, r, c, "trades", 200, &page{Title: messages.Text("trade.title"), D: d, V: map[string]string{"status": f}})
}

type listingContext struct {
	ID    string
	Title string
	Type  domain.ListingType
	Price string
	Unit  string
	Owner string
}

type proposeData struct {
	Members []option
	// NoCounterparty is set when no other active member exists, so the page
	// explains the empty choice instead of offering only "Choose a member"
	// (UX-028).
	NoCounterparty bool
	Review         *review
	Card           *balanceCard
	Listing        *listingContext
}

type review struct {
	Sentence   string
	Counter    string
	Amount     string
	Unit       string
	Before     balanceVM
	After      balanceVM
	AvailNow   string
	AvailAfter string
	Reserve    bool
	Expires    int
	TooMuch    bool
	Listing    *listingContext
}

// resolveListingContext loads an active listing owned by another active member.
// Unknown, paused, archived, own, or cross-network IDs return nil so nothing leaks.
func (c *rc) resolveListingContext(id string) (*domain.Listing, *listingContext) {
	if id == "" {
		return nil, nil
	}
	l, err := c.s.svc.GetListing(c.ctx, c.actor, c.netID(), id)
	if err != nil || l.Status != domain.ListingActive || l.MemberID == c.Me.ID {
		return nil, nil
	}
	owner, ok := c.activeOther(l.MemberID)
	if !ok {
		return nil, nil
	}
	lc := &listingContext{ID: l.ID, Title: l.Title, Type: l.Type, Owner: owner}
	if l.Price != nil {
		lc.Price = domain.FormatAmount(*l.Price, c.Net.Policy.Decimals)
		lc.Unit = unitFor(c.Net.Policy.CurrencyName, *l.Price, c.Net.Policy.Decimals)
	}
	return l, lc
}

func (c *rc) counterpartyOptions() []option {
	var o []option
	all, err := c.activeMembers()
	if err != nil {
		return nil
	}
	seen := map[string]int{}
	for _, e := range all {
		if e.MemberID != c.Me.ID {
			seen[e.DisplayName]++
		}
	}
	for _, e := range all {
		if e.MemberID != c.Me.ID {
			label := e.DisplayName
			if seen[label] > 1 { // SEC-016: same-named members differ by their member reference
				label = messages.Text("trade.member_with_reference", label, memberRef(e.MemberID))
			}
			o = append(o, option{e.MemberID, label})
		}
	}
	return o
}

func (s *server) proposeForm(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isActive() {
		s.fail(w, r, domain.Forbidden("only active members can propose trades"))
		return
	}
	q := r.URL.Query()
	v := map[string]string{
		"counterparty_id": q.Get("to"),
		"direction":       "",
		"listing_id":      q.Get("listing"),
		"amount":          q.Get("amount"),
	}
	if dir := q.Get("direction"); dir == "pay" || dir == "request" {
		v["direction"] = dir
	}
	if l, _ := c.resolveListingContext(v["listing_id"]); l != nil {
		if v["counterparty_id"] == "" {
			v["counterparty_id"] = l.MemberID
		}
		if v["direction"] == "" {
			if l.Type == domain.ListingRequest {
				v["direction"] = "request"
			} else {
				v["direction"] = "pay"
			}
		}
		if v["amount"] == "" && l.Price != nil {
			v["amount"] = domain.FormatAmount(*l.Price, c.Net.Policy.Decimals)
		}
	}
	if v["direction"] == "" {
		v["direction"] = "pay"
	}
	s.renderPropose(w, r, c, 200, &page{Title: messages.Text("trade.propose.title"), V: v})
}

func (s *server) renderPropose(w http.ResponseWriter, r *http.Request, c *rc, st int, p *page) {
	opts := c.counterpartyOptions()
	var card *balanceCard
	if b, err := s.svc.GetBalance(r.Context(), c.actor, c.netID()); err == nil {
		card = makeCard(b, c.Net.Policy.CurrencyName)
	}
	_, lc := c.resolveListingContext(p.V["listing_id"])
	p.D = &proposeData{
		Members:        append([]option{{"", messages.Text("trade.propose.choose_member")}}, opts...),
		NoCounterparty: len(opts) == 0,
		Card:           card,
		Listing:        lc,
	}
	p.Warn = c.limitNotice()
	s.render(w, r, c, "propose", st, p)
}

func (c *rc) amountHelp() string {
	d := c.Net.Policy.Decimals
	return messages.Text("trade.propose.amount_help", d, domain.FormatAmount(1250, d))
}

func (s *server) proposePost(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isActive() {
		s.fail(w, r, domain.Forbidden("only active members can propose trades"))
		return
	}
	v := formValues(r)
	p := &page{Title: messages.Text("trade.propose.title"), V: v}
	step := r.PostFormValue("step")
	if step == "back" {
		s.renderPropose(w, r, c, 200, p)
		return
	}
	dec := c.Net.Policy.Decimals
	var fe []fieldErr
	cp, _ := c.activeOther(v["counterparty_id"])
	if cp == "" {
		fe = append(fe, fieldErr{"counterparty_id", messages.Text("trade.propose.counterparty_required")})
	}
	dir := service.Direction(v["direction"])
	if dir != service.ProposerPays && dir != service.ProposerIsPaid {
		fe = append(fe, fieldErr{"direction", messages.Text("trade.propose.direction_required")})
	}
	amount, err := domain.ParseAmount(v["amount"], dec)
	if err != nil || amount <= 0 {
		msg := c.amountHelp()
		if de, ok := err.(*domain.Error); ok && len(de.Fields) > 0 && strings.Contains(de.Fields[0].Detail, "decimal") {
			msg = messages.Text("trade.propose.amount_decimals", dec)
		}
		fe = append(fe, fieldErr{"amount", msg})
	} else if step != "confirm" && amount > c.Net.Policy.MaxTxAmount {
		// Confirmation delegates the current policy and committed idempotent
		// result to the service; a later policy change must not break a replay.
		fe = append(fe, fieldErr{"amount", messages.Text("validation.refusal.amount_exceeds", plainAmt(c.Net.Policy.MaxTxAmount, dec))})
	}
	if len(fe) > 0 {
		p.Errors, p.Summary = fe, messages.Text("trade.propose.invalid")
		s.renderPropose(w, r, c, 422, p)
		return
	}
	if step != "confirm" {
		rv, err := c.buildReview(cp, dir, amount, v["listing_id"])
		if err != nil {
			if sum, fields, ok := c.refuse(err); ok {
				p.Summary, p.Errors = sum, fields
				s.renderPropose(w, r, c, 422, p)
				return
			}
			s.fail(w, r, err)
			return
		}
		p.Title = messages.Text("trade.review.title")
		p.D = rv
		s.render(w, r, c, "propose_review", 200, p)
		return
	}
	t, err := s.svc.ProposeTransaction(r.Context(), c.actor, c.netID(), service.ProposeInput{CounterpartyID: v["counterparty_id"],
		Direction: dir, Amount: amount, ListingID: v["listing_id"], Note: v["note"], IdempotencyKey: idemKey(r)})
	if err != nil {
		if sum, f, ok := c.refuse(err); ok {
			p.Summary, p.Errors = sum, f
			if code := domain.CodeOf(err); code == domain.CodeValidation || code == domain.CodeAmountExceeds {
				s.renderPropose(w, r, c, 422, p)
				return
			}
			rv, reviewErr := c.buildReview(cp, dir, amount, v["listing_id"])
			if reviewErr != nil {
				if summary, fields, ok := c.refuse(reviewErr); ok {
					p.Summary, p.Errors = summary, fields
					s.renderPropose(w, r, c, 422, p)
					return
				}
				s.fail(w, r, reviewErr)
				return
			}
			p.Title, p.D = messages.Text("trade.review.title"), rv
			s.render(w, r, c, "propose_review", 422, p)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, r, messages.Text("trade.propose.sent", cp))
	http.Redirect(w, r, c.base()+"/trades/"+t.ID, http.StatusSeeOther)
}

func (c *rc) buildReview(cp string, dir service.Direction, amount int64, listingID string) (*review, error) {
	b, err := c.s.svc.GetBalance(c.ctx, c.actor, c.netID())
	if err != nil {
		return nil, err
	}
	pol := c.Net.Policy
	delta := amount
	if dir == service.ProposerPays {
		delta = -amount
	}
	after, balanceOK := domain.AddBounded(b.Balance, delta)
	available, availableOK := domain.AddChecked(b.Available, delta)
	if !balanceOK || !availableOK {
		return nil, domain.Invalid("amount", messages.Text("trade.review.range_detail"))
	}
	u := unitFor(pol.CurrencyName, amount, pol.Decimals)
	a := domain.FormatAmount(amount, pol.Decimals)
	_, lc := c.resolveListingContext(listingID)
	rv := &review{Counter: cp, Amount: a, Unit: u, Before: makeBalance(b.Balance, b.Decimals, pol.CurrencyName),
		After: makeBalance(after, b.Decimals, pol.CurrencyName), AvailNow: minus(plainAmt(b.Available, b.Decimals)),
		AvailAfter: minus(plainAmt(available, b.Decimals)), Expires: pol.ProposalExpiryDays, Listing: lc}
	if dir == service.ProposerPays {
		rv.Sentence = messages.Text("trade.sentence.pay", cp, a, u)
		rv.Reserve = true
		rv.TooMuch = amount > b.Available
	} else {
		rv.Sentence = messages.Text("trade.sentence.receive", cp, a, u)
	}
	return rv, nil
}

type tradeDetail struct {
	Tx           *domain.Transaction
	Row          txRow
	Payer        string
	Payee        string
	Explain      string
	History      []histRow
	Accept       bool
	Decline      bool
	Cancel       bool
	Dispute      bool
	Report       bool
	DisputeID    string
	WhyNot       string
	Party        bool
	Reverse      bool // an administrator who is not a party may reverse it (FR-066)
	ListingID    string
	ListingTitle string
	ListingType  domain.ListingType
	// Times in the viewer's display zone.
	Proposed, Expires, Posted, DisputeDeadline template.HTML
}

type histRow struct {
	Label string
	At    any
}

func (s *server) tradeDetail(w http.ResponseWriter, r *http.Request, c *rc) {
	v, err := s.svc.GetTransaction(r.Context(), c.actor, c.netID(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	n := c.memberNames()
	t := v.Tx
	d := &tradeDetail{Tx: t, Payer: n.of(t.PayerMemberID), Payee: n.of(t.PayeeMemberID), Explain: statusExplain(t.Status),
		Party: t.IsParty(c.Me.ID)}
	d.Report = c.isActive() && d.Party && t.PayerMemberID != "" && t.PayeeMemberID != "" && t.PayerMemberID != t.PayeeMemberID
	if t.ListingID != "" {
		if l, err := s.svc.GetListing(r.Context(), c.actor, c.netID(), t.ListingID); err == nil {
			d.ListingID, d.ListingTitle, d.ListingType = l.ID, l.Title, l.Type
		}
	}
	if d.Party {
		d.Row = c.row(t, n)
	} else {
		d.Row.Status, _ = statusLabel(t, c.Me, n)
	}
	d.Row.ReversedBy = n.reversedBy(t, c.Net.Policy.CurrencyName, c.Net.Policy.Decimals) // UX-017, also for a non-party administrator
	for _, h := range v.History {
		d.History = append(d.History, histRow{Label: historyWord(h.From, h.To), At: c.when(h.OccurredAt)})
	}
	if t.Status == domain.TxProposed {
		switch {
		case d.Party && t.CreatedBy != c.Me.ID && c.isActive():
			d.Accept, d.Decline = true, true
		case d.Party && t.CreatedBy != c.Me.ID && c.Me.Status == domain.MemberSuspended:
			d.Decline = true
			d.WhyNot = messages.Text("trade.detail.suspended_accept")
		case d.Party && t.CreatedBy == c.Me.ID:
			d.Cancel = true
		case !d.Party && c.isAdmin():
			d.Cancel = true
		}
	}
	if t.Status == domain.TxCompleted && t.Kind == domain.KindTrade && d.Party {
		if !c.isActive() {
			d.WhyNot = messages.Text("trade.detail.inactive_dispute")
		} else if t.DisputeDeadlineAt != nil && s.opts.Clock.Now().After(*t.DisputeDeadlineAt) {
			d.WhyNot = messages.Text("trade.detail.dispute_window_closed")
		} else {
			d.Dispute = true
		}
	}
	d.Proposed = c.when(t.ProposedAt)
	if t.ExpiresAt != nil {
		d.Expires = c.when(*t.ExpiresAt)
	}
	if t.CompletedAt != nil {
		d.Posted = c.when(*t.CompletedAt)
	}
	if t.DisputeDeadlineAt != nil && t.Kind == domain.KindTrade {
		d.DisputeDeadline = c.when(*t.DisputeDeadlineAt)
	}
	d.Reverse = c.isAdmin() && !d.Party && t.Kind != domain.KindReversal && t.Status == domain.TxCompleted && t.ReversedTotal < t.Amount
	if t.Status == domain.TxDisputed && (d.Party || c.isAdmin() || c.isReviewer()) {
		if dv, err := s.svc.GetDisputeForTx(r.Context(), c.actor, c.netID(), t.ID); err == nil {
			d.DisputeID = dv.Dispute.ID
		}
	}
	s.render(w, r, c, "trade_detail", 200, &page{Title: messages.Text("trade.detail.title"), D: d})
}

func historyWord(from, to domain.TxStatus) string {
	w := statusWord(to)
	if from == "" {
		return messages.Text("trade.history.proposed")
	}
	return w
}

func statusWord(s domain.TxStatus) string {
	switch s {
	case domain.TxProposed:
		return messages.Text("trade.status.pending")
	case domain.TxAccepted, domain.TxCompleted:
		return messages.Text("trade.status.completed")
	case domain.TxDeclined:
		return messages.Text("trade.status.declined")
	case domain.TxCancelled:
		return messages.Text("trade.status.cancelled")
	case domain.TxExpired:
		return messages.Text("trade.status.expired")
	case domain.TxDisputed:
		return messages.Text("trade.status.disputed")
	case domain.TxReversed:
		return messages.Text("trade.status.reversed")
	}
	t := string(s)
	return strings.ToUpper(t[:1]) + t[1:]
}
