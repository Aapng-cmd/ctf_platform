package handlers

import (
	"testing"

	"github.com/aapng-cmd/ctf_platform/internal/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestClearADTeamsAndServicesKeepsTheArchive(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:adclear?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	err = db.AutoMigrate(
		&models.User{}, &models.Team{}, &models.TeamRoster{},
		&models.ADService{}, &models.ADInstance{},
		&models.ADEvent{}, &models.ADSnapshot{}, &models.ADResult{}, &models.ADCoeff{},
		&models.Challenge{},
	)
	if err != nil {
		t.Fatal(err)
	}
	team := models.Team{Name: "alpha", Password: "hash"}
	if err := db.Create(&team).Error; err != nil {
		t.Fatal(err)
	}
	user := models.User{Name: "ada", Email: "ada@ad.test", Password: "hash", TeamID: &team.ID}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.TeamRoster{TeamID: team.ID, UserID: user.ID, Name: user.Name}).Error; err != nil {
		t.Fatal(err)
	}
	svc := models.ADService{Name: "bucket", Port: 18101, Active: true}
	if err := db.Create(&svc).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.ADInstance{TeamID: team.ID, ServiceID: svc.ID, Host: "10.255.66.1"}).Error; err != nil {
		t.Fatal(err)
	}
	ended := team.Created
	ev := models.ADEvent{Started: team.Created, Ended: &ended}
	if err := db.Create(&ev).Error; err != nil {
		t.Fatal(err)
	}
	board := `{"archive":true,"services":[{"id":1,"name":"bucket"}],"teams":[{"account_id":1,"name":"alpha","score":14,"pos":1}]}`
	if err := db.Create(&models.ADSnapshot{EventID: ev.ID, Round: 1, Board: board}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.ADCoeff{EventID: ev.ID, Round: 0, Attack: 10, RoundSeconds: 60, FlagLife: 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.ADResult{EventID: ev.ID, UserID: user.ID, TeamName: "alpha", Place: 1, Field: 1, Points: 14}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Challenge{Name: "web-1", Category: "Веб", State: "visible"}).Error; err != nil {
		t.Fatal(err)
	}

	(&App{DB: db}).clearADTeamsAndServices()

	var n int64
	db.Model(&models.Team{}).Count(&n)
	if n != 0 {
		t.Fatalf("teams left: %d", n)
	}
	db.Model(&models.TeamRoster{}).Count(&n)
	if n != 0 {
		t.Fatalf("roster left: %d", n)
	}
	db.Model(&models.ADService{}).Count(&n)
	if n != 0 {
		t.Fatalf("services left: %d", n)
	}
	db.Model(&models.ADInstance{}).Count(&n)
	if n != 0 {
		t.Fatalf("instances left: %d", n)
	}
	var saved models.User
	if err := db.First(&saved, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.TeamID != nil {
		t.Fatal("user still points at a team")
	}
	db.Model(&models.ADSnapshot{}).Count(&n)
	if n != 1 {
		t.Fatalf("snapshots = %d", n)
	}
	var shot models.ADSnapshot
	if err := db.First(&shot).Error; err != nil {
		t.Fatal(err)
	}
	if shot.Board != board {
		t.Fatalf("snapshot changed: %s", shot.Board)
	}
	db.Model(&models.ADResult{}).Count(&n)
	if n != 1 {
		t.Fatalf("results = %d", n)
	}
	var result models.ADResult
	if err := db.First(&result).Error; err != nil {
		t.Fatal(err)
	}
	if result.TeamName != "alpha" || result.Points != 14 {
		t.Fatalf("result = %+v", result)
	}
	db.Model(&models.ADCoeff{}).Count(&n)
	if n != 1 {
		t.Fatalf("coeffs = %d", n)
	}
	db.Model(&models.Challenge{}).Count(&n)
	if n != 1 {
		t.Fatalf("jeopardy tasks = %d", n)
	}
	db.Model(&models.ADEvent{}).Count(&n)
	if n != 1 {
		t.Fatalf("events = %d", n)
	}
}
