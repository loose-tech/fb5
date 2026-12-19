package server

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
)

type ViewQuery struct {
	ViewerID      string
	States        []State // resolved for state = ANY($1)
	UserOnlyID    *string // non-nil when querying/filtering useronly rows ($1)
	Signed        bool    // whether to presign/aggregate URLs
	AllowInsecure bool
}

// ViewQueryMiddleware resolves allowed states + viewerID from request/auth,
// stores ViewQuery in Gin context, and calls c.Next().
func ViewQueryMiddleware(defaultSigned bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		viewerID := c.GetString("user_id") // from your auth middleware
		isAdmin := c.GetBool("is_admin")

		q := c.Query("state")
		if q == "" {
			q = "all"
		}

		var states []State
		var userFilter *string

		switch q {
		case "public":
			states = []State{StatePublic}
		case "protected":
			if viewerID == "" {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
				return
			}
			states = []State{StateProtected}
		case "useronly":
			if viewerID == "" {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
				return
			}
			states = []State{StateUser}
			userFilter = &viewerID
		case "all":
			states = []State{StatePublic}
			if viewerID != "" {
				states = append(states, StateProtected, StateUser)
				userFilter = &viewerID
			}
			if isAdmin {
				states = []State{StatePublic, StateProtected, StateUser}
				userFilter = nil
			}
		default:
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid state"})
			return
		}

		signed := defaultSigned
		if c.Query("signed") == "true" {
			signed = true
		} else if c.Query("signed") == "false" {
			signed = false
		}

		c.Set("view_query", ViewQuery{
			ViewerID:      viewerID,
			States:        states,
			UserOnlyID:    userFilter,
			Signed:        signed,
			AllowInsecure: isAdmin && c.Query("insecure") == "true",
		})
		c.Next()
	}
}
