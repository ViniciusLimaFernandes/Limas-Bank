package main

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

const admin = 1

var loginPattern = regexp.MustCompile("^[a-z0-9._-]{2,32}$")

type Command struct {
	Action, RequestID, Login, Password, Name, Kind string
	ID, Round, Amount, Version, Number             int
	hash                                           []byte
}
type Player struct {
	ID, Balance    int
	Name, Login    string
	Joined, Online bool
}
type Bid struct {
	ID, Amount int
	Name, At   string
}
type Round struct {
	ID, Number int
	Kind       string
	Bids       []Bid
}
type Sale struct {
	ID, Number, Winner, Price int
	Kind, Name, At            string
	Direct                    bool
}
type State struct {
	Capacity, Version, Present int
	Admin                      bool
	Me                         *Player
	Players                    []Player
	Active                     *Round
	Sales                      []Sale
	Started                    bool
}
type problem struct {
	Code    int
	Message string
}

func (e problem) Error() string { return e.Message }
func invalid(s string) error    { return problem{422, s} }

var stale = problem{409, "A rodada mudou. Confira o valor atualizado."}
var forbidden = problem{403, "Você não pode fazer isso."}
var expired = problem{401, "Entre novamente."}

func openDB(path, password string, n int) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ok := false
	defer func() {
		if !ok {
			db.Close()
		}
	}()
	if _, err = db.Exec(schema); err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT OR IGNORE INTO config(id,capacity) VALUES(1,?)", n); err != nil {
		return nil, err
	}
	var cap, count int
	if err = tx.QueryRow("SELECT capacity,(SELECT COUNT(*) FROM users) FROM config").Scan(&cap, &count); err != nil {
		return nil, err
	}
	if cap != n {
		return nil, fmt.Errorf("este banco pertence a uma partida de %d pessoas", cap)
	}
	if count == 0 {
		if len(password) < 10 || len(password) > 72 {
			return nil, errors.New("defina ADMIN_PASSWORD com 10 a 72 bytes no primeiro início")
		}
		hash, e := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if e != nil {
			return nil, e
		}
		if _, err = tx.Exec("INSERT INTO users(id,login,name,hash) VALUES(1,'leiloeiro','Leiloeiro',?)", hash); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	ok = true
	return db, nil
}

func query(tx *sql.Tx, q string, read func(*sql.Rows) error, args ...any) error {
	rows, err := tx.Query(q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err = read(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
func snapshot(tx *sql.Tx) (State, error) {
	s := State{Players: []Player{}, Sales: []Sale{}}
	err := tx.QueryRow("SELECT capacity,version,EXISTS(SELECT 1 FROM rounds) FROM config").Scan(&s.Capacity, &s.Version, &s.Started)
	if err != nil {
		return s, err
	}
	err = query(tx, "SELECT id,name,login,joined,balance FROM accounts ORDER BY id", func(row *sql.Rows) error {
		var p Player
		if e := row.Scan(&p.ID, &p.Name, &p.Login, &p.Joined, &p.Balance); e != nil {
			return e
		}
		s.Players = append(s.Players, p)
		return nil
	})
	if err != nil {
		return s, err
	}
	err = query(tx, "SELECT r.id,kind,num,winner,u.name,price,direct,closed FROM rounds r JOIN users u ON winner=u.id ORDER BY r.id", func(row *sql.Rows) error {
		var z Sale
		if e := row.Scan(&z.ID, &z.Kind, &z.Number, &z.Winner, &z.Name, &z.Price, &z.Direct, &z.At); e != nil {
			return e
		}
		s.Sales = append(s.Sales, z)
		return nil
	})
	if err != nil {
		return s, err
	}
	r := Round{Bids: []Bid{}}
	err = tx.QueryRow("SELECT id,kind,num FROM rounds WHERE status='open'").Scan(&r.ID, &r.Kind, &r.Number)
	if err == sql.ErrNoRows {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	s.Active = &r
	err = query(tx, "SELECT uid,name,amount,received FROM bids JOIN users ON uid=users.id WHERE round=? AND seq IN (SELECT MAX(seq) FROM bids WHERE round=? GROUP BY uid) ORDER BY amount DESC,seq", func(row *sql.Rows) error {
		var b Bid
		if e := row.Scan(&b.ID, &b.Name, &b.Amount, &b.At); e != nil {
			return e
		}
		r.Bids = append(r.Bids, b)
		return nil
	}, r.ID, r.ID)
	return s, err
}
func (s State) eligible(kind string) []Player {
	won := map[int]bool{}
	for _, z := range s.Sales {
		if z.Kind == kind {
			won[z.Winner] = true
		}
	}
	var out []Player
	for _, p := range s.Players {
		if !won[p.ID] {
			out = append(out, p)
		}
	}
	return out
}
func execute(tx *sql.Tx, q string, args ...any) error {
	res, err := tx.Exec(q, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return stale
	}
	return nil
}
func sell(tx *sql.Tx, rid, uid, amount int, direct bool, at string) error {
	return execute(tx, "UPDATE rounds SET status='sold',winner=?,price=?,direct=?,closed=? WHERE id=? AND status='open' AND (SELECT balance FROM accounts WHERE id=?)>=?", uid, amount, direct, at, rid, uid, amount)
}

func apply(tx *sql.Tx, s State, uid int, m Command, at string) error {
	if m.Action == "join" {
		if uid == admin {
			return forbidden
		}
		return execute(tx, "UPDATE users SET joined=1 WHERE id=?", uid)
	}
	if m.Action != "bid" && uid != admin {
		return forbidden
	}
	if m.Action == "register" || m.Action == "reset" {
		if len(m.hash) == 0 {
			return invalid("Senha obrigatória.")
		}
		if m.Action == "reset" {
			if m.ID <= admin {
				return forbidden
			}
			if _, err := tx.Exec("DELETE FROM sessions WHERE uid=?", m.ID); err != nil {
				return err
			}
			return execute(tx, "UPDATE users SET hash=?,joined=0 WHERE id=?", m.hash, m.ID)
		}
		if s.Started {
			return invalid("Os cadastros já foram encerrados.")
		}
		if m.ID == 0 && len(s.Players) >= s.Capacity {
			return invalid("A lista está completa.")
		}
		if !loginPattern.MatchString(m.Login) || m.Login == "leiloeiro" || m.Name == "" || utf8.RuneCountInString(m.Name) > 32 {
			return invalid("Confira o nome e o acesso. Use letras sem acento, números, ponto, hífen ou sublinhado no acesso.")
		}
		for _, p := range s.Players {
			if p.ID != m.ID && (p.Login == m.Login || strings.EqualFold(p.Name, m.Name)) {
				return invalid("Nome ou acesso já cadastrado.")
			}
		}
		if m.ID == 0 {
			return execute(tx, "INSERT INTO users(login,name,hash) VALUES(?,?,?)", m.Login, m.Name, m.hash)
		}
		if m.ID <= admin {
			return forbidden
		}
		if _, err := tx.Exec("DELETE FROM sessions WHERE uid=?", m.ID); err != nil {
			return err
		}
		return execute(tx, "UPDATE users SET login=?,name=?,hash=?,joined=0 WHERE id=?", m.Login, m.Name, m.hash, m.ID)
	}
	if m.Version != s.Version {
		return stale
	}
	r := s.Active
	if m.Action == "start" || m.Action == "deliver" {
		if r != nil {
			return stale
		}
		if len(s.Players) != s.Capacity {
			return invalid("Complete os cadastros primeiro.")
		}
		if m.Kind != "Premium" && m.Kind != "Normal" {
			return invalid("Categoria inválida.")
		}
		players := s.eligible(m.Kind)
		if len(players) == 0 || m.Number != s.Capacity-len(players)+1 {
			return stale
		}
		direct := m.Kind == "Premium" && len(players) == 1
		if direct != (m.Action == "deliver") {
			return stale
		}
		if direct {
			if m.ID != players[0].ID {
				return stale
			}
			if players[0].Balance < 90 {
				return invalid("Saldo insuficiente para a entrega de 90 Limas.")
			}
		}
		res, err := tx.Exec("INSERT INTO rounds(kind,num) VALUES(?,?)", m.Kind, m.Number)
		if err != nil {
			return err
		}
		if !direct {
			return nil
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		return sell(tx, int(id), m.ID, 90, true, at)
	}
	if r == nil || m.Round != r.ID {
		return stale
	}
	switch m.Action {
	case "bid":
		var who *Player
		for _, p := range s.eligible(r.Kind) {
			if p.ID == uid {
				who = &p
				break
			}
		}
		if who == nil || !who.Joined {
			return forbidden
		}
		next := 5
		if r.Kind == "Premium" {
			next = 10
		}
		if len(r.Bids) > 0 {
			if r.Bids[0].ID == uid {
				return invalid("Você já está liderando.")
			}
			next += r.Bids[0].Amount
		}
		if m.Amount != next {
			return invalid("Valor incorreto. Confira o próximo lance.")
		}
		if next > who.Balance {
			return invalid("Saldo insuficiente.")
		}
		return execute(tx, "INSERT INTO bids(round,uid,amount,received) VALUES(?,?,?,?)", r.ID, uid, next, at)
	case "cancel":
		if len(r.Bids) > 0 {
			return invalid("Há lances nesta rodada.")
		}
		return execute(tx, "UPDATE rounds SET status='cancelled',closed=? WHERE id=? AND status='open'", at, r.ID)
	case "close":
		if len(r.Bids) == 0 {
			return invalid("Ainda não há lances.")
		}
		b := r.Bids[0]
		return sell(tx, r.ID, b.ID, b.Amount, false, at)
	}
	return invalid("Comando desconhecido.")
}

// An accepted command and its receipt are committed together. No password
// material is stored in the receipt. Account management uses separate requests.
func command(tx *sql.Tx, uid int, m Command, now time.Time) error {
	if len(m.RequestID) < 12 || len(m.RequestID) > 100 {
		return invalid("Identificador inválido.")
	}
	secret := m.Password
	m.Password = ""
	data, _ := json.Marshal(m)
	fp := sha256.Sum256(data)
	var prev []byte
	err := tx.QueryRow("SELECT fingerprint FROM commands WHERE uid=? AND key=?", uid, m.RequestID).Scan(&prev)
	if err == nil {
		if string(prev) != string(fp[:]) || secret != "" {
			return stale
		}
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	s, err := snapshot(tx)
	if err != nil {
		return err
	}
	if err = apply(tx, s, uid, m, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if m.Action != "join" && m.Action != "reset" {
		if err = execute(tx, "UPDATE config SET version=version+1"); err != nil {
			return err
		}
	}
	return execute(tx, "INSERT INTO commands VALUES(?,?,?)", uid, m.RequestID, fp[:])
}
