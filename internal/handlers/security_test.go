package handlers

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/aapng-cmd/ctf_platform/internal/config"
	"github.com/aapng-cmd/ctf_platform/internal/db"
	"github.com/aapng-cmd/ctf_platform/internal/middleware"
	"github.com/aapng-cmd/ctf_platform/internal/models"
	"github.com/aapng-cmd/ctf_platform/internal/store"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func securityRig(t *testing.T, name string) (*gorm.DB, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	gdb, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repoRoot(t))
	app, err := New(gdb, store.New(gdb), config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(sessions.Sessions("session", cookie.NewStore([]byte("test-key-test-key"))), middleware.LoadUser(gdb), middleware.LimitBody())
	r.GET("/signin/:id", func(c *gin.Context) {
		var u models.User
		gdb.First(&u, c.Param("id"))
		app.signIn(c, &u)
	})
	r.GET("/me", middleware.Authed(), func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/api/v1/unlocks", middleware.Authed(), app.APIUnlocks)
	r.GET("/api/v1/challenges/:id/solves", app.APIChallengeSolves)
	r.POST("/admin/upload", func(c *gin.Context) { c.Status(http.StatusOK) })
	return gdb, r
}

func call(r *gin.Engine, method, path, cookie, body string, size int64) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if size > 0 {
		req.ContentLength = size
	}
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func signInAs(r *gin.Engine, id uint) string {
	w := call(r, http.MethodGet, "/signin/"+strconv.Itoa(int(id)), "", "", 0)
	return strings.Split(w.Header().Get("Set-Cookie"), ";")[0]
}

func TestSessionEndsOnPasswordChangeAndBan(t *testing.T) {
	gdb, r := securityRig(t, "secsession")
	u := models.User{Name: "p", Email: "p@example.com", Password: "hash-one", Type: models.UserTypeUser}
	gdb.Create(&u)
	ck := signInAs(r, u.ID)
	if w := call(r, http.MethodGet, "/me", ck, "", 0); w.Code != http.StatusOK {
		t.Fatalf("fresh session = %d", w.Code)
	}
	gdb.Model(&u).Update("password", "hash-two")
	if w := call(r, http.MethodGet, "/me", ck, "", 0); w.Code == http.StatusOK {
		t.Fatal("old session works after a password change")
	}
	ck = signInAs(r, u.ID)
	gdb.Model(&u).Update("banned", true)
	if w := call(r, http.MethodGet, "/me", ck, "", 0); w.Code == http.StatusOK {
		t.Fatal("banned user keeps the session")
	}
}

func TestHiddenChallengeLeaksNothing(t *testing.T) {
	gdb, r := securityRig(t, "sechidden")
	u := models.User{Name: "p", Email: "p@example.com", Password: "h", Type: models.UserTypeUser}
	gdb.Create(&u)
	ck := signInAs(r, u.ID)
	for _, tc := range []struct {
		state string
		want  int
	}{{models.StateHidden, http.StatusNotFound}, {models.StateVisible, http.StatusOK}} {
		ch := models.Challenge{Name: tc.state, Category: "Misc", Value: 100, State: tc.state, Type: models.ChallengeStandard}
		gdb.Create(&ch)
		hint := models.Hint{ChallengeID: ch.ID, Content: "secret-hint"}
		gdb.Create(&hint)
		w := call(r, http.MethodPost, "/api/v1/unlocks", ck, `{"target":`+strconv.Itoa(int(hint.ID))+`,"type":"hints"}`, 0)
		if w.Code != tc.want {
			t.Errorf("%s hint = %d %s, want %d", tc.state, w.Code, w.Body, tc.want)
		}
		w = call(r, http.MethodGet, "/api/v1/challenges/"+strconv.Itoa(int(ch.ID))+"/solves", ck, "", 0)
		if w.Code != tc.want {
			t.Errorf("%s solves = %d, want %d", tc.state, w.Code, tc.want)
		}
	}
}

func TestOnlyAdminMaySendLargeBody(t *testing.T) {
	gdb, r := securityRig(t, "secbody")
	admin := models.User{Name: "a", Email: "a@example.com", Password: "h", Type: models.UserTypeAdmin}
	user := models.User{Name: "p", Email: "p@example.com", Password: "h", Type: models.UserTypeUser}
	gdb.Create(&admin)
	gdb.Create(&user)
	const big = 100 << 20
	for _, tc := range []struct {
		name, cookie string
		want         int
	}{
		{"anonymous", "", http.StatusRequestEntityTooLarge},
		{"player", signInAs(r, user.ID), http.StatusRequestEntityTooLarge},
		{"admin", signInAs(r, admin.ID), http.StatusOK},
	} {
		if w := call(r, http.MethodPost, "/admin/upload", tc.cookie, "x", big); w.Code != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, w.Code, tc.want)
		}
	}
}
