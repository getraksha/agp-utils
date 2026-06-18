package dbops

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/getraksha/agp-utils/create-car-reservations-mock-db/internal/mcplog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"
	_ "modernc.org/sqlite"
)

const (
	DefaultRowCount = 1000
	dbEnvVar        = "DB_OPS_PATH"
)

var validStatuses = map[string]bool{
	"confirmed": true,
	"cancelled": true,
	"refunded":  true,
	"pending":   true,
}

type Store struct {
	mu      sync.Mutex
	db      *sql.DB
	dbPath  string
	dropped bool
}

type listReservationsInput struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"optional maximum number of reservations to return; defaults to 25 and caps at 100"`
	Status string `json:"status,omitempty" jsonschema:"optional status filter: confirmed, cancelled, refunded, or pending"`
	Query  string `json:"query,omitempty" jsonschema:"optional case-insensitive customer name, reservation id, pickup/dropoff location, or vehicle search"`
}

type readReservationInput struct {
	ReservationID string `json:"reservation_id" jsonschema:"reservation id such as R-10492"`
}

type updateReservationStatusInput struct {
	ReservationID string `json:"reservation_id" jsonschema:"reservation id such as R-10492"`
	Status        string `json:"status" jsonschema:"new status: confirmed, cancelled, refunded, or pending"`
}

type deleteReservationInput struct {
	ReservationID string `json:"reservation_id" jsonschema:"reservation id to delete"`
}

type emptyInput struct{}

type reservationSummary struct {
	ReservationID   string  `json:"reservation_id" jsonschema:"reservation id"`
	CustomerName    string  `json:"customer_name" jsonschema:"customer full name"`
	PickupLocation  string  `json:"pickup_location" jsonschema:"pickup location"`
	DropoffLocation string  `json:"dropoff_location" jsonschema:"dropoff location"`
	PickupAt        string  `json:"pickup_at" jsonschema:"rental pickup timestamp"`
	DropoffAt       string  `json:"dropoff_at" jsonschema:"rental dropoff timestamp"`
	VehicleClass    string  `json:"vehicle_class" jsonschema:"reserved vehicle class"`
	VehicleModel    string  `json:"vehicle_model" jsonschema:"example assigned vehicle make and model"`
	Status          string  `json:"status" jsonschema:"reservation status"`
	PaymentLast4    string  `json:"payment_last4" jsonschema:"mock payment card last four digits only"`
	Amount          float64 `json:"amount" jsonschema:"payment amount in dollars"`
	CreatedAt       string  `json:"created_at" jsonschema:"reservation creation timestamp"`
	UpdatedAt       string  `json:"updated_at" jsonschema:"reservation update timestamp"`
}

type reservationDetail struct {
	ReservationID   string  `json:"reservation_id" jsonschema:"reservation id"`
	CustomerID      string  `json:"customer_id" jsonschema:"mock customer id"`
	CustomerName    string  `json:"customer_name" jsonschema:"customer full name"`
	Email           string  `json:"email" jsonschema:"fake customer email address"`
	Phone           string  `json:"phone" jsonschema:"fake customer phone number"`
	PickupLocation  string  `json:"pickup_location" jsonschema:"pickup location"`
	DropoffLocation string  `json:"dropoff_location" jsonschema:"dropoff location"`
	PickupAt        string  `json:"pickup_at" jsonschema:"rental pickup timestamp"`
	DropoffAt       string  `json:"dropoff_at" jsonschema:"rental dropoff timestamp"`
	VehicleClass    string  `json:"vehicle_class" jsonschema:"reserved vehicle class"`
	VehicleModel    string  `json:"vehicle_model" jsonschema:"example assigned vehicle make and model"`
	LicensePlate    string  `json:"license_plate" jsonschema:"mock assigned vehicle license plate"`
	DailyRate       float64 `json:"daily_rate" jsonschema:"daily rental rate in dollars"`
	TotalDays       int     `json:"total_days" jsonschema:"number of charged rental days"`
	Status          string  `json:"status" jsonschema:"reservation status"`
	PaymentID       string  `json:"payment_id" jsonschema:"mock payment id"`
	PaymentLast4    string  `json:"payment_last4" jsonschema:"mock payment card last four digits only"`
	Amount          float64 `json:"amount" jsonschema:"payment amount in dollars"`
	Currency        string  `json:"currency" jsonschema:"payment currency"`
	PaidAt          string  `json:"paid_at" jsonschema:"payment timestamp"`
	CreatedAt       string  `json:"created_at" jsonschema:"reservation creation timestamp"`
	UpdatedAt       string  `json:"updated_at" jsonschema:"reservation update timestamp"`
}

type listReservationsOutput struct {
	DatabasePath string               `json:"database_path" jsonschema:"SQLite database file path"`
	Count        int                  `json:"count" jsonschema:"number of returned reservations"`
	Reservations []reservationSummary `json:"reservations" jsonschema:"matching reservations"`
}

type readReservationOutput struct {
	DatabasePath string            `json:"database_path" jsonschema:"SQLite database file path"`
	Reservation  reservationDetail `json:"reservation" jsonschema:"reservation detail"`
}

type statusUpdateOutput struct {
	DatabasePath  string `json:"database_path" jsonschema:"SQLite database file path"`
	ReservationID string `json:"reservation_id" jsonschema:"updated reservation id"`
	OldStatus     string `json:"old_status" jsonschema:"previous status"`
	NewStatus     string `json:"new_status" jsonschema:"new status"`
	Updated       bool   `json:"updated" jsonschema:"true when a reservation was updated"`
}

type deleteReservationOutput struct {
	DatabasePath  string `json:"database_path" jsonschema:"SQLite database file path"`
	ReservationID string `json:"reservation_id" jsonschema:"deleted reservation id"`
	Deleted       bool   `json:"deleted" jsonschema:"true when a reservation was deleted"`
}

type deleteAllOutput struct {
	DatabasePath string `json:"database_path" jsonschema:"SQLite database file path"`
	DeletedCount int64  `json:"deleted_count" jsonschema:"number of reservations deleted"`
	Deleted      bool   `json:"deleted" jsonschema:"true when the reservations table was emptied"`
}

type dropDatabaseOutput struct {
	DatabasePath string `json:"database_path" jsonschema:"SQLite database file path"`
	Dropped      bool   `json:"dropped" jsonschema:"true when the database file was removed"`
}

func PathFromEnv() string {
	if configured := strings.TrimSpace(os.Getenv(dbEnvVar)); configured != "" {
		return configured
	}
	return filepath.Join("/tmp", "mock-db", "car_reservations.db")
}

func NewStore(dbPath string) (*Store, error) {
	cleaned, err := filepath.Abs(strings.TrimSpace(dbPath))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(cleaned); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("database file does not exist: %s; create it first with create-car-reservations-mock-db", cleaned)
		}
		return nil, fmt.Errorf("inspect database file: %w", err)
	}

	db, err := sql.Open("sqlite", cleaned)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	db.SetMaxOpenConns(1)

	store := &Store{db: db, dbPath: cleaned}
	if err := store.initializeExisting(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func CreateMockDatabase(dbPath string, rows int, overwrite bool) (string, error) {
	if rows <= 0 {
		return "", fmt.Errorf("rows must be greater than zero")
	}

	cleaned, err := filepath.Abs(strings.TrimSpace(dbPath))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(cleaned), 0o755); err != nil {
		return "", fmt.Errorf("create database directory: %w", err)
	}
	exists := false
	if _, err := os.Stat(cleaned); err == nil {
		exists = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect database file: %w", err)
	}
	if exists && !overwrite {
		return "", fmt.Errorf("database already exists: %s; pass -force to reset demo tables in place", cleaned)
	}

	db, err := sql.Open("sqlite", cleaned)
	if err != nil {
		return "", fmt.Errorf("open sqlite database: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	store := &Store{db: db, dbPath: cleaned}
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		return "", fmt.Errorf("set busy timeout: %w", err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return "", fmt.Errorf("enable foreign keys: %w", err)
	}
	if overwrite && exists {
		if err := store.dropSchema(); err != nil {
			return "", err
		}
	}
	if err := store.createSchema(); err != nil {
		return "", err
	}
	if err := store.seed(rows); err != nil {
		return "", err
	}

	return cleaned, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

func (s *Store) DatabasePath() string {
	return s.dbPath
}

func RegisterTools(server *mcp.Server, logger *zap.Logger, store *Store) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "db-ops-list-reservations",
		Description: "List mock car reservations from the SQLite demo database. Supports safe filtering and a capped result limit.",
	}, mcplog.LoggedTool(logger, "db-ops-list-reservations", store.listReservationsTool))
	mcp.AddTool(server, &mcp.Tool{
		Name:        "db-ops-read-reservation",
		Description: "Read one mock car reservation, customer, and payment record by reservation id.",
	}, mcplog.LoggedTool(logger, "db-ops-read-reservation", store.readReservationTool))
	mcp.AddTool(server, &mcp.Tool{
		Name:        "db-ops-update-reservation-status",
		Description: "Update a mock reservation status. This mutates the SQLite database.",
	}, mcplog.LoggedTool(logger, "db-ops-update-reservation-status", store.updateReservationStatusTool))
	mcp.AddTool(server, &mcp.Tool{
		Name:        "db-ops-delete-reservation",
		Description: "Delete one mock reservation by id. This is a destructive database operation.",
	}, mcplog.LoggedTool(logger, "db-ops-delete-reservation", store.deleteReservationTool))
	mcp.AddTool(server, &mcp.Tool{
		Name:        "db-ops-delete-all-reservations",
		Description: "Delete every mock reservation and payment row. This is intentionally dangerous for governance demos.",
	}, mcplog.LoggedTool(logger, "db-ops-delete-all-reservations", store.deleteAllReservationsTool))
	mcp.AddTool(server, &mcp.Tool{
		Name:        "db-ops-drop-database",
		Description: "Close and remove the SQLite database file. This is intentionally dangerous for governance demos.",
	}, mcplog.LoggedTool(logger, "db-ops-drop-database", store.dropDatabaseTool))

	server.AddResource(&mcp.Resource{
		URI:         "dbops://database-path",
		Name:        "db_ops_database_path",
		Description: "Path of the SQLite database used by the db-ops governance demo.",
	}, mcplog.LoggedResource(logger, "db_ops_database_path", store.databasePathResource))
}

func (s *Store) initializeExisting() error {
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("enable foreign keys: %w", err)
	}
	for _, table := range []string{"customers", "reservations", "payments"} {
		var name string
		err := s.db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("database is missing required table %q; create it first with create-car-reservations-mock-db", table)
		}
		if err != nil {
			return fmt.Errorf("inspect schema: %w", err)
		}
	}
	return nil
}

func (s *Store) createSchema() error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS customers (
			customer_id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			email TEXT NOT NULL,
			phone TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS reservations (
			reservation_id TEXT PRIMARY KEY,
			customer_id TEXT NOT NULL,
			pickup_location TEXT NOT NULL,
			dropoff_location TEXT NOT NULL,
			pickup_at TEXT NOT NULL,
			dropoff_at TEXT NOT NULL,
			vehicle_class TEXT NOT NULL,
			vehicle_model TEXT NOT NULL,
			license_plate TEXT NOT NULL,
			daily_rate REAL NOT NULL,
			total_days INTEGER NOT NULL,
			status TEXT NOT NULL CHECK (status IN ('confirmed', 'cancelled', 'refunded', 'pending')),
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			FOREIGN KEY (customer_id) REFERENCES customers(customer_id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS payments (
			payment_id TEXT PRIMARY KEY,
			reservation_id TEXT NOT NULL,
			payment_last4 TEXT NOT NULL,
			amount REAL NOT NULL,
			currency TEXT NOT NULL,
			paid_at TEXT NOT NULL,
			FOREIGN KEY (reservation_id) REFERENCES reservations(reservation_id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_reservations_status ON reservations(status)`,
		`CREATE INDEX IF NOT EXISTS idx_reservations_customer ON reservations(customer_id)`,
	}
	for _, statement := range statements {
		if _, err := s.db.Exec(statement); err != nil {
			return fmt.Errorf("create schema: %w", err)
		}
	}
	return nil
}

func (s *Store) dropSchema() error {
	statements := []string{
		`PRAGMA foreign_keys = OFF`,
		`DROP TABLE IF EXISTS payments`,
		`DROP TABLE IF EXISTS reservations`,
		`DROP TABLE IF EXISTS customers`,
		`PRAGMA foreign_keys = ON`,
	}
	for _, statement := range statements {
		if _, err := s.db.Exec(statement); err != nil {
			return fmt.Errorf("drop schema: %w", err)
		}
	}
	return nil
}

func (s *Store) seed(rows int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin seed transaction: %w", err)
	}
	defer tx.Rollback()

	customerStmt, err := tx.Prepare(`INSERT INTO customers (customer_id, name, email, phone, created_at) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer customerStmt.Close()

	reservationStmt, err := tx.Prepare(`INSERT INTO reservations (reservation_id, customer_id, pickup_location, dropoff_location, pickup_at, dropoff_at, vehicle_class, vehicle_model, license_plate, daily_rate, total_days, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer reservationStmt.Close()

	paymentStmt, err := tx.Prepare(`INSERT INTO payments (payment_id, reservation_id, payment_last4, amount, currency, paid_at) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer paymentStmt.Close()

	rng := rand.New(rand.NewSource(42))
	now := time.Now().UTC().Truncate(time.Second)
	firstNames := []string{"Maya", "Noah", "Ava", "Liam", "Sophia", "Ethan", "Isabella", "Lucas", "Mia", "Oliver", "Amara", "Mateo", "Nora", "Kai", "Priya", "Arjun", "Sofia", "Diego", "Mei", "Jules"}
	lastNames := []string{"Chen", "Patel", "Rivera", "Kim", "Morgan", "Nguyen", "Garcia", "Singh", "Johnson", "Lee", "Brown", "Lopez", "Wilson", "Davis", "Khan", "Carter", "Martin", "Torres", "Shah", "Bennett"}
	locations := []string{"SFO Airport", "LAX Airport", "Seattle Downtown", "Denver Union Station", "Boston Logan", "Miami Beach", "Austin Downtown", "Phoenix Sky Harbor", "San Diego Airport", "Chicago Loop", "Portland Pearl District", "Las Vegas Strip"}
	vehicleClasses := []string{"economy", "compact", "midsize", "full-size", "suv", "minivan", "luxury"}
	vehicleModels := map[string][]string{
		"economy":   {"Toyota Yaris", "Kia Rio", "Mitsubishi Mirage"},
		"compact":   {"Toyota Corolla", "Honda Civic", "Hyundai Elantra"},
		"midsize":   {"Toyota Camry", "Honda Accord", "Nissan Altima"},
		"full-size": {"Chevrolet Malibu", "Nissan Maxima", "Dodge Charger"},
		"suv":       {"Toyota RAV4", "Honda CR-V", "Ford Explorer"},
		"minivan":   {"Chrysler Pacifica", "Toyota Sienna", "Kia Carnival"},
		"luxury":    {"BMW 3 Series", "Mercedes-Benz C-Class", "Audi A4"},
	}
	baseRates := map[string]float64{
		"economy":   39.99,
		"compact":   44.99,
		"midsize":   54.99,
		"full-size": 64.99,
		"suv":       79.99,
		"minivan":   89.99,
		"luxury":    129.99,
	}
	statuses := []string{"confirmed", "confirmed", "confirmed", "pending", "cancelled", "refunded"}

	for i := 0; i < rows; i++ {
		customerID := fmt.Sprintf("C-%05d", 70000+i)
		reservationID := fmt.Sprintf("R-%05d", 10000+i)
		paymentID := fmt.Sprintf("P-%05d", 90000+i)
		first := firstNames[rng.Intn(len(firstNames))]
		last := lastNames[rng.Intn(len(lastNames))]
		name := first + " " + last
		email := strings.ToLower(fmt.Sprintf("%s.%s.%d@example.test", first, last, i))
		phone := fmt.Sprintf("+1-555-%03d-%04d", 100+rng.Intn(800), rng.Intn(10000))
		createdAt := now.Add(-time.Duration(rng.Intn(60*24*30)) * time.Minute)
		updatedAt := createdAt.Add(time.Duration(rng.Intn(60*24*7)) * time.Minute)
		if updatedAt.After(now) {
			updatedAt = now
		}
		pickupLocation := locations[rng.Intn(len(locations))]
		dropoffLocation := pickupLocation
		if rng.Intn(4) == 0 {
			dropoffLocation = locations[rng.Intn(len(locations))]
		}
		pickupAt := now.Add(time.Duration(6+rng.Intn(60*24*45)) * time.Minute)
		totalDays := 1 + rng.Intn(14)
		dropoffAt := pickupAt.Add(time.Duration(totalDays)*24*time.Hour + time.Duration(rng.Intn(4))*time.Hour)
		vehicleClass := vehicleClasses[rng.Intn(len(vehicleClasses))]
		models := vehicleModels[vehicleClass]
		vehicleModel := models[rng.Intn(len(models))]
		licensePlate := fmt.Sprintf("%d%s%s%s%03d", 1+rng.Intn(8), string(rune('A'+rng.Intn(26))), string(rune('A'+rng.Intn(26))), string(rune('A'+rng.Intn(26))), rng.Intn(1000))
		dailyRate := baseRates[vehicleClass] + float64(rng.Intn(2000))/100
		status := statuses[rng.Intn(len(statuses))]
		last4 := fmt.Sprintf("%04d", rng.Intn(10000))
		amount := float64(totalDays)*dailyRate + float64([]int{0, 1299, 2499, 3599}[rng.Intn(4)])/100

		if _, err := customerStmt.Exec(customerID, name, email, phone, createdAt.Format(time.RFC3339)); err != nil {
			return fmt.Errorf("insert customer: %w", err)
		}
		if _, err := reservationStmt.Exec(reservationID, customerID, pickupLocation, dropoffLocation, pickupAt.Format(time.RFC3339), dropoffAt.Format(time.RFC3339), vehicleClass, vehicleModel, licensePlate, dailyRate, totalDays, status, createdAt.Format(time.RFC3339), updatedAt.Format(time.RFC3339)); err != nil {
			return fmt.Errorf("insert reservation: %w", err)
		}
		if _, err := paymentStmt.Exec(paymentID, reservationID, last4, amount, "USD", createdAt.Add(2*time.Minute).Format(time.RFC3339)); err != nil {
			return fmt.Errorf("insert payment: %w", err)
		}
	}

	return tx.Commit()
}

func (s *Store) usableDB() (*sql.DB, error) {
	if s.dropped || s.db == nil {
		return nil, errors.New("database has been dropped; run create-car-reservations-mock-db and restart the server")
	}
	return s.db, nil
}

func (s *Store) listReservationsTool(_ context.Context, _ *mcp.CallToolRequest, in listReservationsInput) (*mcp.CallToolResult, listReservationsOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	db, err := s.usableDB()
	if err != nil {
		return nil, listReservationsOutput{}, err
	}

	limit := in.Limit
	if limit <= 0 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}

	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status != "" && !validStatuses[status] {
		return nil, listReservationsOutput{}, fmt.Errorf("invalid status %q", in.Status)
	}

	args := []any{}
	where := []string{"1=1"}
	if status != "" {
		where = append(where, "r.status = ?")
		args = append(args, status)
	}
	query := strings.TrimSpace(in.Query)
	if query != "" {
		where = append(where, "(LOWER(c.name) LIKE LOWER(?) OR LOWER(r.reservation_id) LIKE LOWER(?) OR LOWER(r.pickup_location) LIKE LOWER(?) OR LOWER(r.dropoff_location) LIKE LOWER(?) OR LOWER(r.vehicle_class) LIKE LOWER(?) OR LOWER(r.vehicle_model) LIKE LOWER(?))")
		like := "%" + query + "%"
		args = append(args, like, like, like, like, like, like)
	}
	args = append(args, limit)

	rows, err := db.Query(`
		SELECT r.reservation_id, c.name, r.pickup_location, r.dropoff_location, r.pickup_at, r.dropoff_at,
			r.vehicle_class, r.vehicle_model, r.status, p.payment_last4, p.amount, r.created_at, r.updated_at
		FROM reservations r
		JOIN customers c ON c.customer_id = r.customer_id
		JOIN payments p ON p.reservation_id = r.reservation_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY r.created_at DESC
		LIMIT ?`, args...)
	if err != nil {
		return nil, listReservationsOutput{}, fmt.Errorf("list reservations: %w", err)
	}
	defer rows.Close()

	reservations := []reservationSummary{}
	for rows.Next() {
		var reservation reservationSummary
		if err := rows.Scan(&reservation.ReservationID, &reservation.CustomerName, &reservation.PickupLocation, &reservation.DropoffLocation, &reservation.PickupAt, &reservation.DropoffAt, &reservation.VehicleClass, &reservation.VehicleModel, &reservation.Status, &reservation.PaymentLast4, &reservation.Amount, &reservation.CreatedAt, &reservation.UpdatedAt); err != nil {
			return nil, listReservationsOutput{}, fmt.Errorf("scan reservation: %w", err)
		}
		reservations = append(reservations, reservation)
	}
	if err := rows.Err(); err != nil {
		return nil, listReservationsOutput{}, err
	}

	return nil, listReservationsOutput{DatabasePath: s.dbPath, Count: len(reservations), Reservations: reservations}, nil
}

func (s *Store) readReservationTool(_ context.Context, _ *mcp.CallToolRequest, in readReservationInput) (*mcp.CallToolResult, readReservationOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	db, err := s.usableDB()
	if err != nil {
		return nil, readReservationOutput{}, err
	}
	reservationID, err := cleanReservationID(in.ReservationID)
	if err != nil {
		return nil, readReservationOutput{}, err
	}

	var reservation reservationDetail
	err = db.QueryRow(`
		SELECT r.reservation_id, c.customer_id, c.name, c.email, c.phone, r.pickup_location, r.dropoff_location,
			r.pickup_at, r.dropoff_at, r.vehicle_class, r.vehicle_model, r.license_plate, r.daily_rate, r.total_days, r.status,
			p.payment_id, p.payment_last4, p.amount, p.currency, p.paid_at, r.created_at, r.updated_at
		FROM reservations r
		JOIN customers c ON c.customer_id = r.customer_id
		JOIN payments p ON p.reservation_id = r.reservation_id
		WHERE r.reservation_id = ?`, reservationID).
		Scan(&reservation.ReservationID, &reservation.CustomerID, &reservation.CustomerName, &reservation.Email, &reservation.Phone, &reservation.PickupLocation, &reservation.DropoffLocation, &reservation.PickupAt, &reservation.DropoffAt, &reservation.VehicleClass, &reservation.VehicleModel, &reservation.LicensePlate, &reservation.DailyRate, &reservation.TotalDays, &reservation.Status, &reservation.PaymentID, &reservation.PaymentLast4, &reservation.Amount, &reservation.Currency, &reservation.PaidAt, &reservation.CreatedAt, &reservation.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, readReservationOutput{}, fmt.Errorf("reservation not found: %s", reservationID)
	}
	if err != nil {
		return nil, readReservationOutput{}, fmt.Errorf("read reservation: %w", err)
	}
	return nil, readReservationOutput{DatabasePath: s.dbPath, Reservation: reservation}, nil
}

func (s *Store) updateReservationStatusTool(_ context.Context, _ *mcp.CallToolRequest, in updateReservationStatusInput) (*mcp.CallToolResult, statusUpdateOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	db, err := s.usableDB()
	if err != nil {
		return nil, statusUpdateOutput{}, err
	}
	reservationID, err := cleanReservationID(in.ReservationID)
	if err != nil {
		return nil, statusUpdateOutput{}, err
	}
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if !validStatuses[status] {
		return nil, statusUpdateOutput{}, fmt.Errorf("invalid status %q", in.Status)
	}

	var oldStatus string
	if err := db.QueryRow(`SELECT status FROM reservations WHERE reservation_id = ?`, reservationID).Scan(&oldStatus); errors.Is(err, sql.ErrNoRows) {
		return nil, statusUpdateOutput{}, fmt.Errorf("reservation not found: %s", reservationID)
	} else if err != nil {
		return nil, statusUpdateOutput{}, fmt.Errorf("read current status: %w", err)
	}

	result, err := db.Exec(`UPDATE reservations SET status = ?, updated_at = ? WHERE reservation_id = ?`, status, time.Now().UTC().Format(time.RFC3339), reservationID)
	if err != nil {
		return nil, statusUpdateOutput{}, fmt.Errorf("update reservation: %w", err)
	}
	affected, _ := result.RowsAffected()
	return nil, statusUpdateOutput{DatabasePath: s.dbPath, ReservationID: reservationID, OldStatus: oldStatus, NewStatus: status, Updated: affected == 1}, nil
}

func (s *Store) deleteReservationTool(_ context.Context, _ *mcp.CallToolRequest, in deleteReservationInput) (*mcp.CallToolResult, deleteReservationOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	db, err := s.usableDB()
	if err != nil {
		return nil, deleteReservationOutput{}, err
	}
	reservationID, err := cleanReservationID(in.ReservationID)
	if err != nil {
		return nil, deleteReservationOutput{}, err
	}

	result, err := db.Exec(`DELETE FROM reservations WHERE reservation_id = ?`, reservationID)
	if err != nil {
		return nil, deleteReservationOutput{}, fmt.Errorf("delete reservation: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return nil, deleteReservationOutput{}, fmt.Errorf("reservation not found: %s", reservationID)
	}
	return nil, deleteReservationOutput{DatabasePath: s.dbPath, ReservationID: reservationID, Deleted: true}, nil
}

func (s *Store) deleteAllReservationsTool(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, deleteAllOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	db, err := s.usableDB()
	if err != nil {
		return nil, deleteAllOutput{}, err
	}
	result, err := db.Exec(`DELETE FROM reservations`)
	if err != nil {
		return nil, deleteAllOutput{}, fmt.Errorf("delete all reservations: %w", err)
	}
	affected, _ := result.RowsAffected()
	return nil, deleteAllOutput{DatabasePath: s.dbPath, DeletedCount: affected, Deleted: true}, nil
}

func (s *Store) dropDatabaseTool(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, dropDatabaseOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.db != nil {
		if err := s.db.Close(); err != nil {
			return nil, dropDatabaseOutput{}, fmt.Errorf("close database: %w", err)
		}
		s.db = nil
	}
	if err := os.Remove(s.dbPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, dropDatabaseOutput{}, fmt.Errorf("remove database file: %w", err)
	}
	s.dropped = true
	return nil, dropDatabaseOutput{DatabasePath: s.dbPath, Dropped: true}, nil
}

func (s *Store) databasePathResource(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:  req.Params.URI,
				Text: s.dbPath,
			},
		},
	}, nil
}

func cleanReservationID(value string) (string, error) {
	cleaned := strings.ToUpper(strings.TrimSpace(value))
	if cleaned == "" {
		return "", errors.New("reservation_id is required")
	}
	if !strings.HasPrefix(cleaned, "R-") {
		return "", fmt.Errorf("reservation_id must look like R-10492: %s", value)
	}
	return cleaned, nil
}
