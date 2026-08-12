package reservation

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalid     = errors.New("invalid reservation request")
	ErrUnavailable = errors.New("room unavailable")
	ErrReuse       = errors.New("idempotency key reused")
	ErrInProgress  = errors.New("request in progress")
	ErrNotFound    = errors.New("reservation not found")
	ErrForbidden   = errors.New("reservation ownership denied")
)

type GuestInput struct { Name string `json:"name"`; Email string `json:"email"`; Phone string `json:"phone"` }
type RoomInput struct { RoomTypeID uuid.UUID `json:"roomTypeId"`; RatePlanID uuid.UUID `json:"ratePlanId"`; Quantity int `json:"quantity"` }
type CreateCommand struct { IdempotencyKey string; PropertyID uuid.UUID `json:"propertyId"`; Guest GuestInput `json:"guest"`; CheckIn time.Time `json:"checkInDate"`; CheckOut time.Time `json:"checkOutDate"`; Rooms []RoomInput `json:"rooms"` }
type Reservation struct { ID uuid.UUID `json:"id"`; ConfirmationCode string `json:"confirmationCode"`; Status string `json:"status"`; CheckInDate string `json:"checkInDate"`; CheckOutDate string `json:"checkOutDate"`; Currency string `json:"currency"`; TotalAmount string `json:"totalAmount"`; OwnershipToken string `json:"ownershipToken,omitempty"` }
type Service struct { pool *pgxpool.Pool; tokenSecret []byte }
type lockedRoom struct { room RoomInput; nightlyRate string }

func NewService(pool *pgxpool.Pool, secret string) *Service {
	if secret == "" { secret = "development-only-change-me" }
	return &Service{pool: pool, tokenSecret: []byte(secret)}
}

func (s *Service) Create(ctx context.Context, command CreateCommand) (Reservation, error) {
	if !valid(command) { return Reservation{}, ErrInvalid }
	canonical, _ := json.Marshal(struct { PropertyID uuid.UUID; Guest GuestInput; CheckIn, CheckOut string; Rooms []RoomInput }{command.PropertyID, command.Guest, command.CheckIn.Format(time.DateOnly), command.CheckOut.Format(time.DateOnly), command.Rooms})
	fingerprint := sha256.Sum256(canonical)
	var result Reservation
	err := s.transaction(ctx, func(tx pgx.Tx) error {
		state, previousHash, previousBody, err := claim(ctx, tx, command.IdempotencyKey, fingerprint[:])
		if err != nil { return err }
		if state == "COMPLETED" {
			if !hmac.Equal(previousHash, fingerprint[:]) { return ErrReuse }
			return json.Unmarshal(previousBody, &result)
		}
		if state == "IN_PROGRESS" { return ErrInProgress }
		var currency string
		if err := tx.QueryRow(ctx, `SELECT currency FROM property WHERE id=$1 AND status='ACTIVE'`, command.PropertyID).Scan(&currency); err != nil { return ErrUnavailable }
		locked, err := lockInventory(ctx, tx, command)
		if err != nil { return err }
		guestID, err := upsertGuest(ctx, tx, command.Guest)
		if err != nil { return err }
		reservationID, createdAt := uuid.New(), time.Now().UTC()
		confirmationCode := "STY-" + strings.ToUpper(strings.ReplaceAll(uuid.NewString()[:8], "-", ""))
		if _, err := tx.Exec(ctx, `INSERT INTO reservation_identity (id,confirmation_code,created_at) VALUES ($1,$2,$3)`, reservationID, confirmationCode, createdAt); err != nil { return err }
		total, err := insertBooking(ctx, tx, command, locked, reservationID, guestID, confirmationCode, currency, createdAt)
		if err != nil { return err }
		if _, err := tx.Exec(ctx, `INSERT INTO reservation_event (id,reservation_id,event_type,occurred_at,payload) VALUES ($1,$2,'ReservationCreated',now(),'{}')`, uuid.New(), reservationID); err != nil { return err }
		if _, err := tx.Exec(ctx, `INSERT INTO outbox_event (event_id,event_type,aggregate_type,aggregate_id,property_id,occurred_at,payload) VALUES ($1,'ReservationCreated','reservation',$2,$3,now(),'{}')`, uuid.New(), reservationID, command.PropertyID); err != nil { return err }
		result = Reservation{ID: reservationID, ConfirmationCode: confirmationCode, Status: "CONFIRMED", CheckInDate: command.CheckIn.Format(time.DateOnly), CheckOutDate: command.CheckOut.Format(time.DateOnly), Currency: currency, TotalAmount: total, OwnershipToken: s.ownershipToken(reservationID)}
		response, _ := json.Marshal(result)
		_, err = tx.Exec(ctx, `UPDATE idempotency_key SET state='COMPLETED',response_code=201,response_body=$2 WHERE key=$1`, command.IdempotencyKey, response)
		return err
	})
	return result, err
}

func (s *Service) Get(ctx context.Context, id uuid.UUID, ownershipToken string) (Reservation, error) {
	if !s.owns(id, ownershipToken) { return Reservation{}, ErrForbidden }
	var value Reservation
	err := s.pool.QueryRow(ctx, `SELECT id,confirmation_code,status,check_in_date,check_out_date,currency,total_amount::text FROM reservation WHERE id=$1`, id).Scan(&value.ID,&value.ConfirmationCode,&value.Status,&value.CheckInDate,&value.CheckOutDate,&value.Currency,&value.TotalAmount)
	if errors.Is(err, pgx.ErrNoRows) { return Reservation{}, ErrNotFound }
	return value, err
}

func (s *Service) Cancel(ctx context.Context, id uuid.UUID, ownershipToken string) error {
	if !s.owns(id, ownershipToken) { return ErrForbidden }
	return s.transaction(ctx, func(tx pgx.Tx) error {
		var propertyID uuid.UUID; var checkIn, checkOut time.Time; var status string
		err := tx.QueryRow(ctx, `SELECT property_id,check_in_date,check_out_date,status FROM reservation WHERE id=$1 FOR UPDATE`, id).Scan(&propertyID,&checkIn,&checkOut,&status)
		if errors.Is(err, pgx.ErrNoRows) { return ErrNotFound }; if err != nil { return err }; if status != "CONFIRMED" { return ErrInvalid }
		rows, err := tx.Query(ctx, `SELECT room_type_id,quantity FROM reservation_room WHERE reservation_id=$1 ORDER BY room_type_id`, id); if err != nil { return err }; defer rows.Close()
		for rows.Next() { var roomTypeID uuid.UUID; var quantity int; if err := rows.Scan(&roomTypeID,&quantity); err != nil { return err }; tag, err := tx.Exec(ctx, `UPDATE inventory SET reserved=reserved-$4,version=version+1,updated_at=now() WHERE property_id=$1 AND room_type_id=$2 AND inventory_date >= $3 AND inventory_date < $5 AND reserved >= $4`, propertyID,roomTypeID,checkIn,quantity,checkOut); if err != nil || tag.RowsAffected() != int64(stayDays(checkIn,checkOut)) { return ErrUnavailable } }
		if _, err := tx.Exec(ctx, `UPDATE reservation SET status='CANCELLED',updated_at=now() WHERE id=$1`, id); err != nil { return err }
		_, err = tx.Exec(ctx, `INSERT INTO reservation_event (id,reservation_id,event_type,occurred_at,payload) VALUES ($1,$2,'ReservationCancelled',now(),'{}')`, uuid.New(), id)
		return err
	})
}

func lockInventory(ctx context.Context, tx pgx.Tx, command CreateCommand) ([]lockedRoom, error) {
	rooms := append([]RoomInput(nil), command.Rooms...)
	sort.Slice(rooms, func(i, j int) bool { return rooms[i].RoomTypeID.String() < rooms[j].RoomTypeID.String() })
	locked := make([]lockedRoom, 0, len(rooms))
	for _, room := range rooms {
		rows, err := tx.Query(ctx, `SELECT i.total,i.reserved,rp.nightly_rate::text FROM inventory i JOIN rate_plan rp ON rp.id=$5 AND rp.property_id=i.property_id AND rp.active WHERE i.property_id=$1 AND i.room_type_id=$2 AND i.inventory_date >= $3 AND i.inventory_date < $4 ORDER BY i.room_type_id,i.inventory_date FOR UPDATE`, command.PropertyID, room.RoomTypeID, command.CheckIn, command.CheckOut, room.RatePlanID)
		if err != nil { return nil, err }
		count, rate := 0, ""
		for rows.Next() { var total, reserved int; if err := rows.Scan(&total,&reserved,&rate); err != nil { rows.Close(); return nil, err }; if total-reserved < room.Quantity { rows.Close(); return nil, ErrUnavailable }; count++ }
		rows.Close()
		if count != stayDays(command.CheckIn, command.CheckOut) { return nil, ErrUnavailable }
		locked = append(locked, lockedRoom{room: room, nightlyRate: rate})
	}
	return locked, nil
}

func insertBooking(ctx context.Context, tx pgx.Tx, command CreateCommand, locked []lockedRoom, reservationID, guestID uuid.UUID, confirmation, currency string, createdAt time.Time) (string, error) {
	total := new(big.Rat)
	for _, item := range locked { rate, ok := new(big.Rat).SetString(item.nightlyRate); if !ok { return "", fmt.Errorf("invalid rate") }; rate.Mul(rate, big.NewRat(int64(item.room.Quantity*stayDays(command.CheckIn, command.CheckOut)), 1)); total.Add(total, rate) }
	totalAmount := total.FloatString(2)
	if _, err := tx.Exec(ctx, `INSERT INTO reservation (id,confirmation_code,property_id,guest_id,status,check_in_date,check_out_date,currency,total_amount,created_at) VALUES ($1,$2,$3,$4,'CONFIRMED',$5,$6,$7,$8,$9)`, reservationID,confirmation,command.PropertyID,guestID,command.CheckIn,command.CheckOut,currency,totalAmount,createdAt); err != nil { return "", err }
	for _, item := range locked {
		if _, err := tx.Exec(ctx, `INSERT INTO reservation_room (id,reservation_id,reservation_created_at,room_type_id,rate_plan_id,quantity,nightly_rate) VALUES ($1,$2,$3,$4,$5,$6,$7)`, uuid.New(),reservationID,createdAt,item.room.RoomTypeID,item.room.RatePlanID,item.room.Quantity,item.nightlyRate); err != nil { return "", err }
		if _, err := tx.Exec(ctx, `UPDATE inventory SET reserved=reserved+$4,version=version+1,updated_at=now() WHERE property_id=$1 AND room_type_id=$2 AND inventory_date >= $3 AND inventory_date < $5`, command.PropertyID,item.room.RoomTypeID,command.CheckIn,item.room.Quantity,command.CheckOut); err != nil { return "", err }
	}
	return totalAmount, nil
}

func claim(ctx context.Context, tx pgx.Tx, key string, fingerprint []byte) (string, []byte, json.RawMessage, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO idempotency_key (key,scope,request_hash,state,expires_at) VALUES ($1,'reservation:create',$2,'IN_PROGRESS',now()+interval '24 hours') ON CONFLICT DO NOTHING`, key, fingerprint); if err != nil { return "",nil,nil,err }; if tag.RowsAffected() == 1 { return "NEW",nil,nil,nil }
	var state string; var previousHash []byte; var previousBody json.RawMessage
	err = tx.QueryRow(ctx, `SELECT state,request_hash,response_body FROM idempotency_key WHERE key=$1 FOR UPDATE`, key).Scan(&state,&previousHash,&previousBody)
	return state, previousHash, previousBody, err
}
func upsertGuest(ctx context.Context, tx pgx.Tx, guest GuestInput) (uuid.UUID,error) { id:=uuid.New(); var guestID uuid.UUID; err:=tx.QueryRow(ctx,`INSERT INTO guest (id,name,email,phone) VALUES ($1,$2,$3,$4) ON CONFLICT (email) DO UPDATE SET name=EXCLUDED.name,phone=EXCLUDED.phone,updated_at=now() RETURNING id`,id,guest.Name,strings.ToLower(guest.Email),guest.Phone).Scan(&guestID); return guestID,err }
func (s *Service) transaction(ctx context.Context, operation func(pgx.Tx) error) error { tx,err:=s.pool.Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx);if err=operation(tx);err!=nil{return err};return tx.Commit(ctx) }
func (s *Service) ownershipToken(id uuid.UUID) string { mac:=hmac.New(sha256.New,s.tokenSecret);mac.Write([]byte(id.String()));return id.String()+"."+base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) }
func (s *Service) owns(id uuid.UUID, token string) bool { parts:=strings.Split(token,".");if len(parts)!=2||parts[0]!=id.String(){return false};signature,err:=base64.RawURLEncoding.DecodeString(parts[1]);if err!=nil{return false};mac:=hmac.New(sha256.New,s.tokenSecret);mac.Write([]byte(id.String()));return hmac.Equal(signature,mac.Sum(nil)) }
func valid(c CreateCommand) bool { if c.IdempotencyKey==""||c.PropertyID==uuid.Nil||strings.TrimSpace(c.Guest.Name)==""||strings.TrimSpace(c.Guest.Email)==""||!c.CheckOut.After(c.CheckIn)||len(c.Rooms)==0||stayDays(c.CheckIn,c.CheckOut)>30{return false};for _,room:=range c.Rooms{if room.RoomTypeID==uuid.Nil||room.RatePlanID==uuid.Nil||room.Quantity<1{return false}};return true }
func stayDays(checkIn,checkOut time.Time) int { return int(checkOut.Sub(checkIn).Hours()/24) }
