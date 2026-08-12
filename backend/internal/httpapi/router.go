package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stayops/backend/internal/apierror"
	"github.com/stayops/backend/internal/reservation"
)

type router struct { pool *pgxpool.Pool; reservations *reservation.Service }
type createRequest struct { PropertyID uuid.UUID `json:"propertyId"`; Guest reservation.GuestInput `json:"guest"`; CheckInDate string `json:"checkInDate"`; CheckOutDate string `json:"checkOutDate"`; Rooms []reservation.RoomInput `json:"rooms"` }
type availabilityItem struct { RoomTypeID uuid.UUID `json:"roomTypeId"`; RoomTypeName string `json:"roomTypeName"`; Capacity int `json:"capacity"`; RatePlanID uuid.UUID `json:"ratePlanId"`; NightlyRate string `json:"nightlyRate"`; AvailableUnits int `json:"availableUnits"` }

func NewRouter(pool *pgxpool.Pool, service *reservation.Service) http.Handler {
	r := &router{pool: pool, reservations: service}
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Request-ID") == "" { request.Header.Set("X-Request-ID", uuid.NewString()) }
		w.Header().Set("X-Request-ID", request.Header.Get("X-Request-ID"))
		w.Header().Set("Access-Control-Allow-Origin", "http://localhost:5173")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Idempotency-Key, X-Guest-Token")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if request.Method == http.MethodOptions { w.WriteHeader(http.StatusNoContent); return }
		if request.Method == http.MethodGet && request.URL.Path == "/healthz" { writeJSON(w,http.StatusOK,map[string]string{"status":"ok"}); return }
		if request.Method == http.MethodGet && strings.HasPrefix(request.URL.Path,"/api/v1/properties/") && strings.HasSuffix(request.URL.Path,"/availability") { r.availability(w,request); return }
		if request.URL.Path == "/api/v1/reservations" && request.Method == http.MethodPost { r.create(w,request); return }
		if strings.HasPrefix(request.URL.Path,"/api/v1/reservations/") { r.reservation(w,request); return }
		writeError(w,request,http.StatusNotFound,"NOT_FOUND","Route not found.")
	})
}

func (r *router) availability(w http.ResponseWriter, request *http.Request) {
	parts := strings.Split(strings.Trim(request.URL.Path,"/"), "/")
	if len(parts) != 5 { writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","Invalid property path."); return }
	propertyID, err := uuid.Parse(parts[3]); if err != nil { writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","Invalid property ID."); return }
	checkIn, err := time.Parse(time.DateOnly, request.URL.Query().Get("checkIn")); if err != nil { writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","checkIn must be an ISO date."); return }
	checkOut, err := time.Parse(time.DateOnly, request.URL.Query().Get("checkOut")); if err != nil || !checkOut.After(checkIn) { writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","checkOut must be after checkIn."); return }
	adults, err := strconv.Atoi(request.URL.Query().Get("adults")); if err != nil || adults < 1 { writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","adults must be a positive integer."); return }
	rows, err := r.pool.Query(request.Context(), `SELECT rt.id,rt.name,rt.capacity,rp.id,rp.nightly_rate::text,MIN(i.total-i.reserved) FROM inventory i JOIN room_type rt ON rt.id=i.room_type_id AND rt.status='ACTIVE' JOIN rate_plan rp ON rp.property_id=i.property_id AND rp.active WHERE i.property_id=$1 AND i.inventory_date >= $2 AND i.inventory_date < $3 AND rt.capacity >= $4::int GROUP BY rt.id,rt.name,rt.capacity,rp.id,rp.nightly_rate HAVING COUNT(*)=($3::date-$2::date) AND MIN(i.total-i.reserved)>0 ORDER BY rt.name`,propertyID,checkIn,checkOut,adults)
	if err != nil { writeError(w,request,http.StatusInternalServerError,"INTERNAL_ERROR","Could not search availability."); return }; defer rows.Close()
	items := []availabilityItem{}
	for rows.Next() { var item availabilityItem; if err := rows.Scan(&item.RoomTypeID,&item.RoomTypeName,&item.Capacity,&item.RatePlanID,&item.NightlyRate,&item.AvailableUnits); err != nil { writeError(w,request,http.StatusInternalServerError,"INTERNAL_ERROR","Could not read availability."); return }; items=append(items,item) }
	writeJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"checkInDate":checkIn.Format(time.DateOnly),"checkOutDate":checkOut.Format(time.DateOnly),"items":items}})
}

func (r *router) create(w http.ResponseWriter, request *http.Request) {
	key := request.Header.Get("Idempotency-Key"); if key == "" { writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","Idempotency-Key is required."); return }
	var input createRequest
	if err := json.NewDecoder(http.MaxBytesReader(w,request.Body,1<<20)).Decode(&input); err != nil { writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","Invalid JSON body."); return }
	checkIn, inErr := time.Parse(time.DateOnly,input.CheckInDate); checkOut,outErr:=time.Parse(time.DateOnly,input.CheckOutDate)
	if inErr != nil || outErr != nil { writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","Stay dates must use YYYY-MM-DD."); return }
	result, err := r.reservations.Create(request.Context(),reservation.CreateCommand{IdempotencyKey:key,PropertyID:input.PropertyID,Guest:input.Guest,CheckIn:checkIn,CheckOut:checkOut,Rooms:input.Rooms})
	if err != nil { writeReservationError(w,request,err); return }
	writeJSON(w,http.StatusCreated,map[string]any{"data":result})
}

func (r *router) reservation(w http.ResponseWriter, request *http.Request) {
	idText := strings.TrimPrefix(request.URL.Path,"/api/v1/reservations/"); cancel := strings.HasSuffix(idText,"/cancel"); idText=strings.TrimSuffix(idText,"/cancel"); idText=strings.TrimSuffix(idText,"/")
	id, err := uuid.Parse(idText); if err != nil { writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","Invalid reservation ID."); return }
	token := request.Header.Get("X-Guest-Token")
	if request.Method == http.MethodGet && !cancel { result,err:=r.reservations.Get(request.Context(),id,token);if err!=nil{writeReservationError(w,request,err);return};writeJSON(w,http.StatusOK,map[string]any{"data":result});return }
	if request.Method == http.MethodPost && cancel { if err:=r.reservations.Cancel(request.Context(),id,token);err!=nil{writeReservationError(w,request,err);return};writeJSON(w,http.StatusOK,map[string]any{"data":map[string]string{"status":"CANCELLED"}});return }
	writeError(w,request,http.StatusNotFound,"NOT_FOUND","Route not found.")
}

func writeReservationError(w http.ResponseWriter, request *http.Request, err error) {
	switch {
	case errors.Is(err,reservation.ErrInvalid): writeError(w,request,http.StatusBadRequest,"VALIDATION_ERROR","The reservation request is invalid.")
	case errors.Is(err,reservation.ErrUnavailable): writeError(w,request,http.StatusConflict,"ROOM_UNAVAILABLE","No inventory remains for the requested dates.")
	case errors.Is(err,reservation.ErrReuse): writeError(w,request,http.StatusConflict,"IDEMPOTENCY_KEY_REUSED","This key was used for another request.")
	case errors.Is(err,reservation.ErrInProgress): writeError(w,request,http.StatusConflict,"REQUEST_IN_PROGRESS","This request is still being processed.")
	case errors.Is(err,reservation.ErrNotFound): writeError(w,request,http.StatusNotFound,"NOT_FOUND","Reservation not found.")
	case errors.Is(err,reservation.ErrForbidden): writeError(w,request,http.StatusForbidden,"FORBIDDEN","Reservation ownership is required.")
	default: writeError(w,request,http.StatusInternalServerError,"INTERNAL_ERROR","An unexpected error occurred.")
	}
}
func writeError(w http.ResponseWriter, request *http.Request, status int, code,message string) { apierror.Write(w,apierror.Error{Code:code,Message:message,RequestID:requestID(request),HTTPStatus:status}) }
func writeJSON(w http.ResponseWriter, status int, value any) { w.Header().Set("Content-Type","application/json; charset=utf-8");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(value) }
func requestID(request *http.Request) string { if id:=request.Header.Get("X-Request-ID");id!="" { return id }; return uuid.NewString() }
