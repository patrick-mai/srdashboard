package meyton

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/go-sql-driver/mysql"
)

// DB is the read-only SSMDB2 connection.
type DB struct {
	db *sql.DB
}

// Open dials MySQL. The poller only runs SELECT.
func Open(host string, port int, user, password, database string) (*DB, error) {
	if host == "" {
		return nil, fmt.Errorf("mysql host is empty")
	}
	if port <= 0 {
		port = 3306
	}
	if database == "" {
		database = "SSMDB2"
	}
	cfg := mysql.NewConfig()
	cfg.User = user
	cfg.Passwd = password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(host, strconv.Itoa(port))
	cfg.DBName = database
	cfg.ParseTime = true
	cfg.Loc = time.Local
	cfg.Timeout = 5 * time.Second
	cfg.ReadTimeout = 10 * time.Second
	cfg.WriteTimeout = 5 * time.Second
	cfg.Params = map[string]string{"charset": "utf8mb4"}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(2 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &DB{db: db}, nil
}

// Close closes the pool.
func (d *DB) Close() error {
	if d == nil || d.db == nil {
		return nil
	}
	return d.db.Close()
}

const activeCardsSQL = `
SELECT s.ScheibenID, s.StandNr,
       IFNULL(s.Nachname, ''), IFNULL(s.Vorname, ''), IFNULL(s.SportpassID, 0),
       IFNULL(s.Disziplin, ''), IFNULL(s.DisziplinID, 0),
       IFNULL(s.Verein, ''), IFNULL(s.VereinsID, 0), IFNULL(s.Mannschaft, '')
FROM Scheiben s
INNER JOIN (
    SELECT StandNr, MAX(ScheibenID) AS ScheibenID
    FROM Scheiben
    WHERE StandNr > 0
    GROUP BY StandNr
) cur ON cur.ScheibenID = s.ScheibenID`

const activeShotsSQL = `
SELECT t.ScheibenID, t.Stellung, t.Treffer,
       IFNULL(t.x, 0), IFNULL(t.y, 0),
       IFNULL(t.Ring, 0), IFNULL(t.Ring01, 0),
       t.Zeitstempel, IFNULL(t.Millisekunden, 0)
FROM Treffer t
INNER JOIN (
    SELECT StandNr, MAX(ScheibenID) AS ScheibenID
    FROM Scheiben
    WHERE StandNr > 0
    GROUP BY StandNr
) cur ON cur.ScheibenID = t.ScheibenID`

// Active loads the latest card per stand and its treffer.
func (d *DB) Active(ctx context.Context) ([]Scheibe, []Treffer, error) {
	if d == nil || d.db == nil {
		return nil, nil, fmt.Errorf("mysql not open")
	}
	rows, err := d.db.QueryContext(ctx, activeCardsSQL)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var cards []Scheibe
	for rows.Next() {
		var s Scheibe
		if err := rows.Scan(&s.ID, &s.Stand, &s.Last, &s.First, &s.Pass, &s.Disziplin, &s.DisziplinID, &s.Verein, &s.VereinID, &s.Mannschaft); err != nil {
			return nil, nil, err
		}
		cards = append(cards, s)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	shotRows, err := d.db.QueryContext(ctx, activeShotsSQL)
	if err != nil {
		return nil, nil, err
	}
	defer shotRows.Close()
	var shots []Treffer
	for shotRows.Next() {
		var t Treffer
		var at sql.NullTime
		var ms sql.NullInt64
		if err := shotRows.Scan(&t.ScheibenID, &t.Stellung, &t.Nr, &t.X, &t.Y, &t.Ring, &t.Ring01, &at, &ms); err != nil {
			return nil, nil, err
		}
		if at.Valid {
			t.At = at.Time
		}
		if ms.Valid {
			t.Millis = int(ms.Int64)
		}
		shots = append(shots, t)
	}
	if err := shotRows.Err(); err != nil {
		return nil, nil, err
	}
	return cards, shots, nil
}
