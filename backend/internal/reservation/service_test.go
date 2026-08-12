package reservation

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestValidCreateCommand(t *testing.T) {
	command := CreateCommand{IdempotencyKey: "key", PropertyID: uuid.New(), Guest: GuestInput{Name: "Ada", Email: "ada@example.test"}, CheckIn: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), CheckOut: time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC), Rooms: []RoomInput{{RoomTypeID: uuid.New(), RatePlanID: uuid.New(), Quantity: 1}}}
	if !valid(command) { t.Fatal("expected command to be valid") }
	command.CheckOut = command.CheckIn
	if valid(command) { t.Fatal("same-day checkout must be invalid") }
}

func TestOwnershipToken(t *testing.T) {
	service := NewService(nil, "test-secret")
	id := uuid.New()
	token := service.ownershipToken(id)
	if !service.owns(id, token) { t.Fatal("expected matching ownership token") }
	if service.owns(uuid.New(), token) { t.Fatal("token must not grant another reservation") }
}
