package reservation

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFinalInventoryConcurrency(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" { t.Skip("DATABASE_URL is required for PostgreSQL integration tests") }
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil { t.Fatal(err) }
	defer pool.Close()

	propertyID, roomTypeID, ratePlanID := uuid.New(), uuid.New(), uuid.New()
	checkIn := time.Now().UTC().AddDate(0, 1, 0).Truncate(24 * time.Hour)
	checkOut := checkIn.AddDate(0, 0, 2)
	if _, err := pool.Exec(ctx, `INSERT INTO property (id,code,name,timezone,currency,status) VALUES ($1,$2,'Concurrency Hotel','UTC','USD','ACTIVE')`, propertyID, "TEST-"+propertyID.String()); err != nil { t.Fatal(err) }
	if _, err := pool.Exec(ctx, `INSERT INTO room_type (id,property_id,code,name,capacity,status) VALUES ($1,$2,'ONE','One room',2,'ACTIVE')`, roomTypeID, propertyID); err != nil { t.Fatal(err) }
	if _, err := pool.Exec(ctx, `INSERT INTO rate_plan (id,property_id,code,name,nightly_rate) VALUES ($1,$2,'FLEX','Flexible',100)`, ratePlanID, propertyID); err != nil { t.Fatal(err) }
	for day := checkIn; day.Before(checkOut); day = day.AddDate(0, 0, 1) { if _, err := pool.Exec(ctx, `INSERT INTO inventory (property_id,room_type_id,inventory_date,total) VALUES ($1,$2,$3,1)`, propertyID,roomTypeID,day); err != nil { t.Fatal(err) } }

	service := NewService(pool, "test-secret")
	start := make(chan struct{}); results := make(chan error, 100); var group sync.WaitGroup
	for index := 0; index < 100; index++ {
		group.Add(1)
		go func() { defer group.Done(); <-start; _, err := service.Create(ctx, CreateCommand{IdempotencyKey: uuid.NewString(), PropertyID: propertyID, Guest: GuestInput{Name: "Ada", Email: uuid.NewString()+"@example.test"}, CheckIn: checkIn, CheckOut: checkOut, Rooms: []RoomInput{{RoomTypeID:roomTypeID,RatePlanID:ratePlanID,Quantity:1}}}); results <- err }()
	}
	close(start); group.Wait(); close(results)
	successes, unavailable := 0, 0
	for err := range results { if err == nil { successes++; continue }; if errors.Is(err, ErrUnavailable) { unavailable++; continue }; if errors.Is(err, pgx.ErrTxClosed) { t.Fatalf("transaction closed unexpectedly: %v", err) }; t.Fatalf("unexpected result: %v", err) }
	if successes != 1 || unavailable != 99 { t.Fatalf("got %d successes and %d unavailable, want 1 and 99", successes, unavailable) }
	var reserved int
	if err := pool.QueryRow(ctx, `SELECT reserved FROM inventory WHERE property_id=$1 AND room_type_id=$2 AND inventory_date=$3`, propertyID,roomTypeID,checkIn).Scan(&reserved); err != nil { t.Fatal(err) }
	if reserved != 1 { t.Fatalf("reserved inventory = %d, want 1", reserved) }
}
