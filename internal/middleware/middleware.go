package middleware

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"

	"github.com/aapng-cmd/ctf_platform/internal/models"
	"github.com/aapng-cmd/ctf_platform/internal/store"
	"github.com/aapng-cmd/ctf_platform/internal/webutil"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const UserKey = "current_user"

func CurrentUser(c *gin.Context) *models.User {
	v, ok := c.Get(UserKey)
	if !ok || v == nil {
		return nil
	}
	u, _ := v.(*models.User)
	return u
}

func LoadUser(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		s := sessions.Default(c)
		id := asUint(s.Get("user_id"))
		if id != 0 {
			var u models.User
			if err := db.Preload("Team").First(&u, id).Error; err == nil {
				// A ban or a password change ends sessions that are already open.
				stamp, _ := s.Get("auth").(string)
				want := webutil.SessionStamp(u.Password)
				if !u.Banned && subtle.ConstantTimeCompare([]byte(stamp), []byte(want)) == 1 {
					c.Set(UserKey, &u)
				}
			}
		}
		c.Next()
	}
}

func SetupGuard(cfg *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/setup") || strings.HasPrefix(path, "/static") || strings.HasPrefix(path, "/swagger") {
			c.Next()
			return
		}
		if !cfg.SetupComplete() {
			c.Redirect(http.StatusFound, "/setup")
			c.Abort()
			return
		}
		c.Next()
	}
}

func Authed() gin.HandlerFunc {
	return func(c *gin.Context) {
		if CurrentUser(c) == nil {
			if wantsJSON(c) {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "errors": []string{"Authentication required"}})
				return
			}
			c.Redirect(http.StatusFound, "/login?next="+url.QueryEscape(webutil.SafeNext(c.Request.URL.RequestURI(), "/challenges")))
			c.Abort()
			return
		}
		c.Next()
	}
}

func Admin() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := CurrentUser(c)
		if u == nil || !u.IsAdmin() {
			if wantsJSON(c) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "errors": []string{"Admins only"}})
				return
			}
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	}
}

func NotBanned() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := CurrentUser(c)
		if u != nil && u.Banned {
			if wantsJSON(c) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "errors": []string{"You have been banned"}})
				return
			}
			c.String(http.StatusForbidden, "You have been banned from this CTF.")
			c.Abort()
			return
		}
		c.Next()
	}
}

func LocalhostOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		// A reverse proxy on loopback would make every client look local.
		// Forwarding headers mean the peer is a proxy, so Swagger stays closed.
		if c.GetHeader("X-Forwarded-For") != "" || c.GetHeader("X-Real-IP") != "" || c.GetHeader("Forwarded") != "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"success": false,
				"errors":  []string{"API documentation is only available from localhost"},
			})
			return
		}
		// Use RemoteAddr only. ClientIP() can be spoofed via X-Forwarded-For
		// unless trusted proxies are disabled; this stays locked to the real peer.
		if webutil.IsLoopback(c.Request.RemoteAddr) {
			c.Next()
			return
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"success": false,
			"errors":  []string{"API documentation is only available from localhost"},
		})
	}
}

func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		// Swagger UI ships its own inline script and is served to localhost only.
		script := "'self' 'unsafe-inline'"
		if !strings.HasPrefix(c.Request.URL.Path, "/swagger") {
			nonce := webutil.RandomHex(16)
			c.Set("csp_nonce", nonce)
			script = "'self' 'nonce-" + nonce + "'"
		}
		h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src "+script+"; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		c.Next()
	}
}

const (
	maxBody      = 12 << 20  // an 8 MB avatar plus the form around it
	maxAdminBody = 520 << 20 // a 512 MB task archive
)

// LimitBody caps the request before the form is parsed. Only a signed-in admin
// may send a task archive. It runs after LoadUser and before CSRF.
func LimitBody() gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := int64(maxBody)
		if u := CurrentUser(c); u != nil && u.IsAdmin() && strings.HasPrefix(c.Request.URL.Path, "/admin/") {
			limit = maxAdminBody
		}
		if c.Request.ContentLength > limit {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "errors": []string{"Request is too large"}})
			return
		}
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		c.Next()
	}
}

func CSRF(cfg *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		s := sessions.Default(c)
		token, _ := s.Get("csrf").(string)
		if token == "" {
			token = webutil.RandomHex(16)
			s.Set("csrf", token)
			_ = s.Save()
		}
		c.Set("csrf", token)
		if c.Request.Method == http.MethodPost || c.Request.Method == http.MethodPut || c.Request.Method == http.MethodPatch || c.Request.Method == http.MethodDelete {
			// Only flag submission from a script skips CSRF, and only when that
			// script sends X-Team-Token. Every other route still requires the token.
			// A finished /setup has nothing to protect: the handler answers 404.
			if skipFlagCSRF(c) || (c.Request.URL.Path == "/setup" && cfg != nil && cfg.SetupComplete()) {
				c.Next()
				return
			}
			got := c.PostForm("nonce")
			if got == "" {
				got = c.GetHeader("CSRF-Token")
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "errors": []string{"Invalid CSRF token"}})
				return
			}
		}
		c.Next()
	}
}

// skipFlagCSRF is the Attack-Defense flag endpoint called with a team token.
// A browser form posts to the same path with the session CSRF token and no header.
func skipFlagCSRF(c *gin.Context) bool {
	if c.Request.Method != http.MethodPost && c.Request.Method != http.MethodPut {
		return false
	}
	if strings.TrimSpace(c.GetHeader("X-Team-Token")) == "" {
		return false
	}
	return c.Request.URL.Path == "/api/v1/ad/flags"
}

func asUint(v any) uint {
	switch n := v.(type) {
	case uint:
		return n
	case int:
		return uint(n)
	case int64:
		return uint(n)
	case float64:
		return uint(n)
	default:
		return 0
	}
}

func wantsJSON(c *gin.Context) bool {
	if strings.HasPrefix(c.Request.URL.Path, "/api/") {
		return true
	}
	accept := c.GetHeader("Accept")
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}
