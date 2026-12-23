package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

//go:embed web
var web embed.FS

type job struct {
	token []byte
	msg   Command
	reply chan error
}
type server struct {
	db      *sql.DB
	queue   chan job
	mu      sync.Mutex
	online  map[int]int
	changed chan struct{}
	limits  map[string][]time.Time
	now     func() time.Time
}

func newServer(db *sql.DB) *server {
	s := &server{db: db, queue: make(chan job, 64), online: map[int]int{}, changed: make(chan struct{}), limits: map[string][]time.Time{}, now: time.Now}
	go s.run()
	return s
}
func (s *server) notify(id, delta int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if delta != 0 {
		s.online[id] += delta
		if s.online[id] > 1 || s.online[id] == 1 && delta < 0 {
			return
		}
	}
	close(s.changed)
	s.changed = make(chan struct{})
}
func (s *server) run() {
	for j := range s.queue {
		err := s.write(j, s.now())
		if err == nil {
			s.notify(0, 0)
		}
		j.reply <- err
	}
}
func (s *server) write(j job, at time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	uid, err := auth(tx, j.token)
	if err != nil {
		return err
	}
	if j.msg.Action == "logout" {
		_, err = tx.Exec("DELETE FROM sessions WHERE token=?", j.token)
	} else {
		err = command(tx, uid, j.msg, at)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

type reader interface{ QueryRow(string, ...any) *sql.Row }

func auth(db reader, token []byte) (int, error) {
	var id int
	err := db.QueryRow("SELECT uid FROM sessions WHERE token=? AND expires>?", token, time.Now().Unix()).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, expired
	}
	return id, err
}
func digest(key string) []byte { h := sha256.Sum256([]byte(key)); return h[:] }
func session(r *http.Request) []byte {
	cookie, err := r.Cookie("limas")
	if err != nil {
		return nil
	}
	return digest(cookie.Value)
}
func setCookie(w http.ResponseWriter, r *http.Request, key string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "limas", Value: key, MaxAge: age, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil || os.Getenv("SECURE_COOKIE") == "1"})
}
func (s *server) login(w http.ResponseWriter, r *http.Request, m Command) error {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	now := time.Now()
	s.mu.Lock()
	for k, ts := range s.limits {
		for len(ts) > 0 && now.Sub(ts[0]) > time.Minute {
			ts = ts[1:]
		}
		if len(ts) == 0 {
			delete(s.limits, k)
		} else {
			s.limits[k] = ts
		}
	}
	if len(s.limits[host]) >= 15 {
		s.mu.Unlock()
		return problem{429, "Muitas tentativas. Aguarde um minuto."}
	}
	s.limits[host] = append(s.limits[host], now)
	s.mu.Unlock()
	var hash []byte
	var uid int
	err := s.db.QueryRow("SELECT id,hash FROM users WHERE login=?", m.Login).Scan(&uid, &hash)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err != nil || bcrypt.CompareHashAndPassword(hash, []byte(m.Password)) != nil {
		return problem{401, "Acesso ou senha incorretos."}
	}
	key := rand.Text()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM sessions WHERE expires<=? OR token=?", now.Unix(), session(r)); err != nil {
		return err
	}
	if err = execute(tx, "INSERT INTO sessions SELECT ?,id,? FROM users WHERE id=? AND hash=?", digest(key), now.Unix()+86400, uid, hash); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	setCookie(w, r, key, 86400)
	return nil
}
func (s *server) post(w http.ResponseWriter, r *http.Request) error {
	if r.Header.Get("X-Limas") != "1" {
		return forbidden
	}
	var m Command
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&m); err != nil {
		return invalid("Dados inválidos.")
	}
	m.Login = strings.ToLower(strings.TrimSpace(m.Login))
	m.Name = strings.TrimSpace(m.Name)
	if m.Action == "login" {
		return s.login(w, r, m)
	}
	key := session(r)
	if m.Action == "register" || m.Action == "reset" {
		uid, err := auth(s.db, key)
		if err != nil {
			return err
		}
		if uid != admin {
			return forbidden
		}
		if len(m.Password) < 6 || len(m.Password) > 72 {
			return invalid("Use uma senha de 6 a 72 bytes.")
		}
		m.hash, err = bcrypt.GenerateFromPassword([]byte(m.Password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
	}
	j := job{key, m, make(chan error, 1)}
	select {
	case s.queue <- j:
	default:
		return problem{503, "Tente novamente."}
	}
	err := <-j.reply
	if err == nil && m.Action == "logout" {
		setCookie(w, r, "", -1)
	}
	return err
}

func (s *server) state(key []byte) (State, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	uid, err := auth(tx, key)
	if err != nil {
		return State{}, err
	}
	v, err := snapshot(tx)
	if err != nil {
		return State{}, err
	}
	v.Admin = uid == admin
	s.mu.Lock()
	for i, p := range v.Players {
		v.Players[i].Online = s.online[p.ID] > 0
		if p.Joined && s.online[p.ID] > 0 {
			v.Present++
		}
		if p.ID == uid {
			v.Me = &v.Players[i]
		}
	}
	s.mu.Unlock()
	if !v.Admin {
		v.Players = nil
	}
	return v, nil
}
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	key := session(r)
	uid, err := auth(s.db, key)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	s.notify(uid, 1)
	defer s.notify(uid, -1)
	tick := time.NewTicker(6 * time.Second)
	defer tick.Stop()
	for {
		s.mu.Lock()
		ch := s.changed
		s.mu.Unlock()
		v, err := s.state(key)
		rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err != nil {
			if errors.Is(err, expired) {
				fmt.Fprint(w, "event: expired\ndata: {}\n\n")
				rc.Flush()
			}
			return
		}
		data, _ := json.Marshal(v)
		if _, err = fmt.Fprintf(w, "data: %s\n\n", data); err != nil || rc.Flush() != nil {
			return
		}
		rc.SetWriteDeadline(time.Time{})
		select {
		case <-r.Context().Done():
			return
		case <-ch:
		case <-tick.C:
		}
	}
}
func fail(w http.ResponseWriter, err error) {
	var p problem
	if !errors.As(err, &p) {
		log.Println(err)
		p = problem{500, "Falha ao salvar ou ler o jogo."}
	}
	http.Error(w, p.Message, p.Code)
}
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	files, _ := fs.Sub(web, "web")
	mux.Handle("GET /", http.FileServer(http.FS(files)))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.Ping(); err != nil {
			fail(w, err)
			return
		}
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.state(session(r))
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	})
	mux.HandleFunc("POST /api/command", func(w http.ResponseWriter, r *http.Request) {
		if err := s.post(w, r); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(204)
	})
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		protected.ServeHTTP(w, r)
	})
}
func main() {
	if len(os.Args) > 1 && os.Args[1] == "health" {
		client := http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get("http://127.0.0.1:8080/health")
		if err != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		resp.Body.Close()
		return
	}
	dir := os.Getenv("DATA_DIR")
	if dir == "" {
		dir = "data"
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		log.Fatal(err)
	}
	n := 12
	if raw := os.Getenv("PLAYERS"); raw != "" {
		n, _ = strconv.Atoi(raw)
	}
	if n < 2 || n > 12 {
		log.Fatal("PLAYERS deve ser de 2 a 12")
	}
	db, err := openDB(filepath.Join(dir, "limas.db"), os.Getenv("ADMIN_PASSWORD"), n)
	if err != nil {
		log.Fatal(err)
	}
	s := newServer(db)
	httpServer := http.Server{Addr: ":8080", Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("Banco Lima’s • porta 8080 • %d participantes", n)
	log.Fatal(httpServer.ListenAndServe())
}
