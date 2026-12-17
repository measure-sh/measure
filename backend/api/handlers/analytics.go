package handlers

import (
	"context"
	"log"
	"time"

	"backend/libs/measure"
	"backend/libs/posthog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fireAppCreatedEvent records app creation after creation succeeds.
// It skips the event if the user lookup fails.
func fireAppCreatedEvent(ctx context.Context, pg *pgxpool.Pool, userID string, teamID, appID uuid.UUID) {
	user := &measure.User{ID: &userID}
	if err := user.GetUserDetails(ctx, pg); err != nil {
		log.Printf("analytics: lookup user %s for app %s failed: %v", userID, appID, err)
		return
	}

	var timeSinceSignupMinutes float64
	if user.CreatedAt != nil {
		timeSinceSignupMinutes = time.Since(*user.CreatedAt).Minutes()
	}
	posthog.Capture(userID, "app_created", map[string]any{
		"schema_version":            "v1",
		"team_id":                   teamID.String(),
		"app_id":                    appID.String(),
		"time_since_signup_minutes": timeSinceSignupMinutes,
	}, map[string]string{"team": teamID.String()})
}
