package persistence

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"log"
	"os"
	"strconv"
	"sync"
	"time"
)

const (
	DbConnTpl                = "postgres://%s:%s@%s:%d/%s"
	DbParticipantTableName   = "participant"
	DbTrialTableName         = "trial"
	DbQuestionnaireTableName = "questionnaire"

	DbParticipantTableDefinition = `CREATE TABLE "%s" (
		id SERIAL PRIMARY KEY,
		data JSONB
	);`
	DbTrialTableDefinition = `CREATE TABLE "%s" (
		%s_id INTEGER NOT NULL,
		id SERIAL,
		data JSONB,
		PRIMARY KEY (%s_id, id),
        FOREIGN KEY (%s_id) REFERENCES %s (id)
	);`
	DbQuestionnaireTableDefinition = `CREATE TABLE IF NOT EXISTS "%s" (
        id SERIAL PRIMARY KEY,
        %s_id INTEGER NOT NULL,
        subscale text not null,
        data JSONB not null,
        FOREIGN KEY (%s_id) REFERENCES %s (id)
    );`
	DbHyperTableDefinition = `CREATE TABLE "%s_data" (
        time TIMESTAMPTZ NOT NULL,
        %s_id INTEGER,
        %s_id INTEGER,
        data JSONB,
        FOREIGN KEY (%s_id, %s_id) REFERENCES %s (%s_id, id)
	);`

	DBInsertStatement              = `INSERT INTO "%s_data" VALUES ($1, $2, $3, $4);`
	DBInsertQuestionnaireStatement = `INSERT INTO "%s" (%s_id, subscale, data) VALUES ($1, $2, $3)`
	DBReadHyperTableQueryTpl       = `SELECT * FROM %s_data WHERE %s_id = $1 AND %s_id = $2;`

	RDefaultConnectionVarName = "connection"
	RDefaultDataQueryVarName  = "dataQuery"
)

var TSConfig *TsConnection

type JsonEvent struct {
	Id      string `json:"id"`
	Message string `json:"msg"`
}

func (a JsonEvent) Value() (driver.Value, error) {
	return json.Marshal(a)
}

func (a *JsonEvent) Scan(value any) error {
	b, ok := value.([]byte)
	if !ok {
		return errors.New("type assertion to []byte failed")
	}
	return json.Unmarshal(b, &a)
}

type TsConnection struct {
	Host     string
	Port     int
	DBName   string
	User     string
	Password string
}

func (c *TsConnection) AsRConnection() string {
	return fmt.Sprintf(
		`dbConnect(RPostgres::Postgres(), dbname='%s', host='%s', port=%d, user='%s', password='%s')`,
		c.DBName,
		c.Host,
		c.Port,
		c.User,
		c.Password,
	)
}
func (c *TsConnection) AsDbUri() string {
	return fmt.Sprintf(DbConnTpl,
		c.User,
		c.Password,
		c.Host,
		c.Port,
		c.DBName,
	)
}

type TimescaleHandler struct {
	ctx        context.Context
	connection *pgxpool.Pool
	writeChan  chan JsonEvent
	done       chan struct{}
	closeOnce  sync.Once

	prefix      string
	participant int
	trial       int
}

// NewTimescaleHandler creates a new PersistenceHandler and creates persistence in TimescaleDB
func NewTimescaleHandler() *TimescaleHandler {
	ph := &TimescaleHandler{}
	return ph
}

func (h *TimescaleHandler) Init() error {
	var err error
	if err = h.connect(false); err != nil {
		return err
	}
	if err = h.verifyDatabase(); err != nil {
		return err
	}
	if err = h.verifyTables(); err != nil {
		return err
	}
	// Set latest participant and trial
	if h.participant, err = h.LastParticipant(); err != nil {
		return fmt.Errorf("participants: %v", err)
	}
	if h.trial, err = h.LastTrial(); err != nil {
		return fmt.Errorf("trials: %v", err)
	}
	h.writeChan = make(chan JsonEvent)
	h.done = make(chan struct{})
	go h.persistRoutine()
	return nil
}

func (h *TimescaleHandler) connect(global bool) error {
	var err error
	if h.ctx == nil {
		h.ctx = context.Background()
	}
	dbPort, err := strconv.Atoi(os.Getenv("PERSIST_TIMESCALE_PORT"))
	if err != nil {
		return err
	}
	TSConfig = &TsConnection{
		Host:     os.Getenv("PERSIST_TIMESCALE_HOST"),
		Port:     dbPort,
		DBName:   "",
		User:     os.Getenv("PERSIST_TIMESCALE_USERNAME"),
		Password: os.Getenv("PERSIST_TIMESCALE_PASSWORD"),
	}
	if !global {
		// Connect to specific DB
		TSConfig.DBName = os.Getenv("PERSIST_TIMESCALE_DATABASE")
	}
	h.connection, err = pgxpool.New(h.ctx, TSConfig.AsDbUri())
	return err
}

func (h *TimescaleHandler) Close() error {
	h.closeOnce.Do(func() {
		if h.done != nil {
			close(h.done)
		}
		if h.connection != nil {
			h.connection.Close()
		}
	})
	return nil
}

func (h *TimescaleHandler) SetPrefix(prefix string) error {
	h.prefix = prefix
	return nil
}

func (h *TimescaleHandler) LastParticipant() (int, error) {
	qry := fmt.Sprintf(`SELECT COALESCE(MAX(id), 0) FROM %s;`, h.tbl(DbParticipantTableName))
	rows, err := h.connection.Query(h.ctx, qry)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		if err = rows.Scan(&h.participant); err != nil {
			return 0, err
		}
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	return h.participant, nil
}

func (h *TimescaleHandler) SetParticipant(participant int) error {
	h.participant = participant
	_, err := h.connection.Exec(h.ctx,
		fmt.Sprintf(
			"INSERT INTO %s (id, data) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING;",
			h.tbl(DbParticipantTableName),
		),
		h.participant,
		make(map[string]any),
	)
	return err
}

func (h *TimescaleHandler) AddParticipantData(data any) error {
	qry := fmt.Sprintf(
		"UPDATE %s SET data = data || '[$1]'::jsonb WHERE id = $2;",
		h.tbl(DbParticipantTableName),
	)
	js, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = h.connection.Exec(h.ctx, qry, js, h.participant)
	return err
}

func (h *TimescaleHandler) LastTrial() (int, error) {
	qry := fmt.Sprintf(`SELECT COALESCE(MAX(id), 0) FROM %s WHERE %s_id = $1;`, h.tbl(DbTrialTableName), DbParticipantTableName)
	rows, err := h.connection.Query(h.ctx, qry, h.participant)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		if err = rows.Scan(&h.trial); err != nil {
			return 0, err
		}
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	return h.trial, nil
}

func (h *TimescaleHandler) SetTrial(trial int) error {
	h.trial = trial
	_, err := h.connection.Exec(h.ctx,
		fmt.Sprintf(
			"INSERT INTO %s (%s_id, id, data) VALUES ($1, $2, $3) ON CONFLICT (%s_id, id) DO UPDATE SET data = $3;",
			h.tbl(DbTrialTableName),
			DbParticipantTableName,
			DbParticipantTableName,
		),
		h.participant,
		h.trial,
		make(map[string]any),
	)
	return err
}

func (h *TimescaleHandler) SaveQuestionnaire(subscale string, data []byte) error {
	qry := fmt.Sprintf(DBInsertQuestionnaireStatement, h.tbl(DbQuestionnaireTableName), DbParticipantTableName)
	_, err := h.connection.Exec(h.ctx, qry, h.participant, subscale, data)
	return err
}

func (h *TimescaleHandler) AddTrialData(data any) error {
	qry := fmt.Sprintf(
		"UPDATE %s SET data = data || '[$1]'::jsonb WHERE %s_id = $2 AND id = $3;",
		h.tbl(DbTrialTableName),
		DbParticipantTableName,
	)
	js, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = h.connection.Exec(h.ctx, qry, js, h.participant, h.trial)
	return err
}

// persistRoutine reads from the persistence channel and writes to the file
func (h *TimescaleHandler) persistRoutine() {
	log.Println("Start persistence routine")
	qry := fmt.Sprintf(DBInsertStatement, h.tbl(DbTrialTableName))
	for {
		select {
		case <-h.done:
			return
		case buf := <-h.writeChan:
			if _, err := h.connection.Exec(
				h.ctx,
				qry,
				time.Now(),
				h.participant,
				h.trial,
				buf,
			); err != nil {
				log.Printf("Error on Part %d, Trial %d: %v\n", h.participant, h.trial, err)
			}
		}
	}
}

func (h *TimescaleHandler) AddEntry(id string, msg proto.Message) error {
	buf, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	event := JsonEvent{
		Id:      id,
		Message: string(buf),
	}
	if h.writeChan == nil {
		return errors.New("timescale persistence is not initialized")
	}
	select {
	case h.writeChan <- event:
		return nil
	case <-h.done:
		return errors.New("timescale persistence is closed")
	}
}

func (h *TimescaleHandler) GetTrialQuery() string {
	return fmt.Sprintf(DBReadHyperTableQueryTpl, h.tbl(DbTrialTableName), DbParticipantTableName, DbTrialTableName)
}

func (h *TimescaleHandler) verifyDatabase() error {
	ctx := context.Background()
	tx, err := h.connection.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	dbName := os.Getenv("PERSIST_TIMESCALE_DATABASE")
	qry := "SELECT EXISTS (SELECT FROM pg_catalog.pg_database WHERE datname = $1);"
	var dbExists bool
	rows, err := tx.Query(
		h.ctx,
		qry,
		dbName,
	)
	if err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	for rows.Next() {
		if err = rows.Scan(&dbExists); err != nil {
			rows.Close()
			_ = tx.Rollback(ctx)
			return err
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		_ = tx.Rollback(ctx)
		return err
	}
	rows.Close()
	if !dbExists {
		// Create Database
		qry = fmt.Sprintf(
			`CREATE DATABASE "%s" WITH OWNER "%s" ENCODING 'UTF8' LC_COLLATE = 'en_US.utf8' LC_CTYPE = 'en_US.utf8';`,
			dbName,
			os.Getenv("PERSIST_TIMESCALE_USERNAME"),
		)
		if _, err = h.connection.Exec(h.ctx, qry); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
	}
	return tx.Commit(ctx)
}

func (h *TimescaleHandler) verifyTables() error {
	tExist, err := h.tablesExists()
	if err != nil {
		return err
	}
	if !tExist {
		return h.createTables()
	}
	return nil
}

func (h *TimescaleHandler) tablesExists() (bool, error) {
	qry := `SELECT EXISTS (SELECT FROM pg_catalog.pg_tables WHERE schemaname = 'public' AND tablename = $1);`
	var tableExists bool
	if err := h.connection.QueryRow(
		h.ctx,
		qry,
		h.tbl(DbParticipantTableName),
	).Scan(&tableExists); err != nil {
		log.Println(err)
		return false, err
	}
	return tableExists, nil
}

func (h *TimescaleHandler) createTables() error {
	var err error
	// 1. Participant
	qry := fmt.Sprintf(
		DbParticipantTableDefinition,
		h.tbl(DbParticipantTableName),
	)
	if _, err = h.connection.Exec(
		h.ctx,
		qry,
	); err != nil {
		return err
	}
	// 2. Trial
	qry = fmt.Sprintf(
		DbTrialTableDefinition,
		h.tbl(DbTrialTableName),
		DbParticipantTableName,
		DbParticipantTableName,
		DbParticipantTableName,
		h.tbl(DbParticipantTableName),
	)
	if _, err = h.connection.Exec(
		h.ctx,
		qry,
	); err != nil {
		return err
	}
	// 3. Questionnaire
	qry = fmt.Sprintf(
		DbQuestionnaireTableDefinition,
		h.tbl(DbQuestionnaireTableName),
		DbParticipantTableName,
		DbParticipantTableName,
		h.tbl(DbParticipantTableName),
	)
	if _, err = h.connection.Exec(
		h.ctx,
		qry,
	); err != nil {
		return err
	}
	// 4. Trial data hypertable
	qry = fmt.Sprintf(
		DbHyperTableDefinition,
		h.tbl(DbTrialTableName),
		DbParticipantTableName,
		DbTrialTableName,
		DbParticipantTableName,
		DbTrialTableName,
		h.tbl(DbTrialTableName),
		DbParticipantTableName,
	)
	if _, err = h.connection.Exec(
		h.ctx,
		qry,
	); err != nil {
		return err
	}
	return nil
}

func (h *TimescaleHandler) tbl(name string) string {
	return h.prefix + "_" + name + "s"
}
