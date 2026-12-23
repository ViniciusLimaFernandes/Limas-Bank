package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

type fixture struct {
	t    *testing.T
	s    *server
	h    http.Handler
	path string
	n    int
}

func setup(t *testing.T, n int) *fixture {
	f := &fixture{t: t, path: filepath.Join(t.TempDir(), "test.db"), n: n}
	f.open()
	t.Cleanup(f.stop)
	for i := 1; i <= n+1; i++ {
		if i > 1 {
			login := fmt.Sprintf("player%d", i)
			_, err := f.s.db.Exec("INSERT INTO users(id,login,name,hash,joined) VALUES(?,?,?,?,1)", i, login, login, []byte("unused"))
			if err != nil {
				t.Fatal(err)
			}
		}
		_, err := f.s.db.Exec("INSERT INTO sessions VALUES(?,?,?)", digest(fmt.Sprint(i)), i, time.Now().Unix()+1000)
		if err != nil {
			t.Fatal(err)
		}
	}
	return f
}
func (f *fixture) open() {
	db, err := openDB(f.path, "test-only-password", f.n)
	if err != nil {
		f.t.Fatal(err)
	}
	f.s = newServer(db)
	f.h = f.s.handler()
}
func (f *fixture) stop() { close(f.s.queue); f.s.db.Close() }
func (f *fixture) state() State {
	v, err := f.s.state(digest("1"))
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}
func (f *fixture) make(action string, amount int) Command {
	v := f.state()
	m := Command{RequestID: rand.Text(), Action: action, Version: v.Version, Amount: amount}
	if v.Active != nil {
		m.Round = v.Active.ID
	}
	return m
}
func (f *fixture) request(id int, m Command) *httptest.ResponseRecorder {
	b, _ := json.Marshal(m)
	r := httptest.NewRequest("POST", "/api/command", bytes.NewReader(b))
	r.AddCookie(&http.Cookie{Name: "limas", Value: fmt.Sprint(id)})
	r.Header.Set("X-Limas", "1")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}
func (f *fixture) expect(id int, m Command, status int) {
	f.t.Helper()
	w := f.request(id, m)
	if w.Code != status {
		f.t.Fatalf("%s by %d: expected %d, got %d %s", m.Action, id, status, w.Code, w.Body.String())
	}
}
func (f *fixture) start(kind string, num int) {
	f.t.Helper()
	m := f.make("start", 0)
	m.Kind = kind
	m.Number = num
	f.expect(admin, m, 204)
}
func (f *fixture) bid(id, n int) { f.t.Helper(); f.expect(id, f.make("bid", n), 204) }
func (f *fixture) close()        { f.t.Helper(); f.expect(admin, f.make("close", 0), 204) }

func TestParty(t *testing.T) {
	f := setup(t, 12)
	for i := 1; i < 12; i++ {
		f.start("Premium", i)
		if i > 1 {
			f.expect(2, f.make("bid", 10), 403)
		}
		f.bid(i+1, 10)
		f.close()
	}
	m := f.make("deliver", 0)
	m.Kind = "Premium"
	m.Number = 12
	m.ID = 13
	f.expect(admin, m, 204)
	f.expect(admin, m, 204)
	for i := 1; i <= 12; i++ {
		f.start("Normal", i)
		f.bid(i+1, 5)
		f.close()
	}
	s := f.state()
	sum, spent := 0, 0
	for _, p := range s.Players {
		sum += p.Balance
	}
	for _, v := range s.Sales {
		spent += v.Price
	}
	if len(s.Sales) != 24 || sum != 940 || spent != 260 || !s.Sales[11].Direct || s.Players[11].Balance != 5 {
		t.Fatal(s)
	}
}
func TestConcurrent(t *testing.T) {
	f := setup(t, 12)
	f.s.now = func() time.Time { return time.Unix(12345678, 0) }
	f.start("Premium", 1)
	m := f.make("bid", 10)
	start := make(chan struct{})
	results := make(chan int, 12)
	for id := 2; id <= 13; id++ {
		go func() { <-start; results <- f.request(id, m).Code }()
	}
	close(start)
	wins := 0
	for range 12 {
		switch code := <-results; code {
		case 204:
			wins++
		case 409:
		default:
			t.Fatal(code)
		}
	}
	s := f.state()
	if wins != 1 || len(s.Active.Bids) != 1 {
		t.Fatal(s)
	}
	first := s.Active.Bids[0].ID
	f.expect(first, m, 204)
	f.expect(first, f.make("bid", 20), 422)
	other := 2
	if first == 2 {
		other = 3
	}
	closeCmd := f.make("close", 0)
	f.bid(other, 20)
	f.expect(1, closeCmd, 409)
	if f.state().Players[other-2].Balance != 100 {
		t.Fatal("early debit")
	}
	f.close()
	f.expect(first, m, 204)
	if f.state().Sales[0].Winner != other {
		t.Fatal("wrong winner")
	}
}
func TestRestartAndRollback(t *testing.T) {
	f := setup(t, 3)
	f.start("Normal", 1)
	f.expect(1, f.make("close", 0), 422)
	old := f.make("bid", 5)
	f.expect(1, f.make("cancel", 0), 204)
	f.start("Normal", 1)
	f.expect(2, old, 409)
	f.expect(2, f.make("bid", 10), 422)
	f.bid(2, 5)
	f.expect(1, f.make("cancel", 0), 422)
	closeCmd := f.make("close", 0)
	f.stop()
	f.open()
	if _, err := f.s.db.Exec("CREATE TEMP TRIGGER broken BEFORE INSERT ON commands BEGIN SELECT RAISE(ABORT,'test rollback'); END"); err != nil {
		t.Fatal(err)
	}
	f.expect(1, closeCmd, 500)
	if v := f.state(); v.Active == nil || v.Players[0].Balance != 100 || len(v.Sales) > 0 {
		t.Fatal(v)
	}
	f.stop()
	f.open()
	f.expect(1, closeCmd, 204)
	f.stop()
	f.open()
	f.expect(1, closeCmd, 204)
	if v := f.state(); v.Players[0].Balance != 95 || len(v.Sales) != 1 {
		t.Fatal(v)
	}
}
func TestInsufficientAndPermissions(t *testing.T) {
	f := setup(t, 2)
	f.start("Normal", 1)
	f.expect(0, f.make("bid", 5), 401)
	f.expect(2, f.make("close", 0), 403)
	f.bid(2, 5)
	f.bid(3, 10)
	f.bid(2, 15)
	f.close()
	f.start("Premium", 1)
	for i := 1; i <= 8; i++ {
		f.bid(2+i%2, i*10)
	}
	f.bid(3, 90)
	f.expect(2, f.make("bid", 100), 422)
	f.close()
	m := f.make("deliver", 0)
	m.Kind = "Premium"
	m.Number = 2
	m.ID = 2
	f.expect(1, m, 422)
	v, e := f.s.state(digest("2"))
	if e != nil || v.Players != nil || v.Me.Balance != 85 || v.Active != nil {
		t.Fatal(e, v)
	}
}
func TestCloseBidRace(t *testing.T) {
	f := setup(t, 3)
	f.start("Normal", 1)
	f.bid(2, 5)
	sale, bid := f.make("close", 0), f.make("bid", 10)
	ch := make(chan int)
	go func() { ch <- f.request(1, sale).Code }()
	go func() { ch <- f.request(3, bid).Code }()
	a, b := <-ch, <-ch
	if a+b != 204+409 {
		t.Fatal(a, b)
	}
	v := f.state()
	if v.Active != nil {
		if v.Active.Bids[0].ID != 3 || len(v.Sales) != 0 {
			t.Fatal(v)
		}
	} else if len(v.Sales) != 1 || v.Sales[0].Winner != 2 {
		t.Fatal(v)
	}
}

func TestLoginResetAndOrigin(t *testing.T) {
	f := setup(t, 2)
	authReq := Command{Action: "login", Login: "leiloeiro", Password: "test-only-password"}
	r := f.request(0, authReq)
	if r.Code != 204 || len(r.Result().Cookies()) != 1 {
		t.Fatal(r.Code)
	}
	cookie := r.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("cookie flags")
	}
	st, e := f.s.state(digest(cookie.Value))
	if e != nil || !st.Admin {
		t.Fatal(e)
	}
	req := httptest.NewRequest("POST", "http://game.local/api/command", bytes.NewBufferString(`{"Action":"logout"}`))
	req.AddCookie(cookie)
	req.Header.Set("Origin", "http://other.example")
	req.Header.Set("X-Limas", "1")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("cross-origin command accepted")
	}
	m := f.make("reset", 0)
	m.ID = 2
	m.Password = "player-password"
	f.expect(3, m, 403)
	f.expect(1, m, 204)
	if _, err := f.s.state(digest("2")); err != expired {
		t.Fatal("old session still active")
	}
	r = f.request(0, Command{Action: "login", Login: "PLAYER2", Password: m.Password})
	if r.Code != 204 {
		t.Fatal(r.Code)
	}
	st, e = f.s.state(digest(r.Result().Cookies()[0].Value))
	if e != nil || st.Players != nil || st.Me == nil || st.Me.Joined || st.Me.Balance != 100 {
		t.Fatal(st, e)
	}
}

func TestThreePlayers(t *testing.T) {
	f := setup(t, 3)
	f.start("Premium", 1)
	f.bid(3, 10)
	f.bid(2, 20)
	f.bid(4, 30)
	f.bid(2, 40)
	f.close()
	f.start("Premium", 2)
	f.bid(4, 10)
	f.bid(3, 20)
	f.close()
	m := f.make("deliver", 0)
	m.Kind = "Premium"
	m.ID = 4
	m.Number = 3
	f.expect(1, m, 204)
	v := f.state()
	for i, want := range []int{60, 80, 10} {
		if v.Players[i].Balance != want {
			t.Fatal(v)
		}
	}
	f.start("Normal", 1)
	f.bid(3, 5)
	f.bid(4, 10)
	f.close()
	if f.state().Players[2].Balance != 0 {
		t.Fatal("expected zero balance")
	}
}
