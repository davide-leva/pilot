package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"pilot/internal/agents"
	"pilot/internal/logs"
	"pilot/internal/monitor"
	"pilot/internal/operations"
	"strconv"
	"time"
	_ "time/tzdata"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"pilot"
	"pilot/internal/secrets"
	"pilot/internal/server"
	"pilot/internal/settings"
)

func main() {
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(12)
	goose.SetBaseFS(pilot.Assets)
	if err = goose.SetDialect("postgres"); err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if len(os.Args) == 2 && os.Args[1] == "setup-code" {
		code, err := server.SetupCode(ctx, db)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(code)
		return
	}
	if err = goose.UpContext(ctx, db, "migrations"); err != nil {
		log.Fatal(err)
	}
	if err = server.Bootstrap(ctx, db, os.Getenv("PILOT_ADMIN_PASSWORD")); err != nil {
		log.Fatal(err)
	}
	if err = settings.Load(ctx, db); err != nil {
		log.Fatal(err)
	}
	vault, err := secrets.Open(ctx, db, "/state/secrets.key")
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) == 3 && os.Args[1] == "register-hook" {
		result, e := server.RegisterProjectHook(ctx, db, vault, os.Args[2])
		if e != nil {
			log.Fatal(e)
		}
		json.NewEncoder(os.Stdout).Encode(result)
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "check-build" {
		result, e := server.CheckBuild(ctx, db, vault, os.Args[2])
		if e != nil {
			log.Fatal(e)
		}
		json.NewEncoder(os.Stdout).Encode(result)
		return
	}
	if len(os.Args) >= 3 && (os.Args[1] == "publish-service" || os.Args[1] == "sync-service-proxy") {
		id, e := strconv.ParseInt(os.Args[2], 10, 64)
		if e != nil || id <= 0 || len(os.Args) > 4 {
			log.Fatal("publish-service ID [PIANO]")
		}
		var user int64
		if db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='admin'").Scan(&user) != nil {
			log.Fatal("Amministratore non disponibile")
		}
		if os.Args[1] == "sync-service-proxy" {
			if len(os.Args) != 3 {
				log.Fatal("sync-service-proxy ID")
			}
			if err = server.SyncServiceProxy(context.Background(), db, vault, user, id); err != nil {
				log.Fatal(err)
			}
			fmt.Println("Proxy NPM verificato")
			return
		}
		var plan string
		if len(os.Args) == 4 {
			plan = os.Args[3]
		}
		result, e := server.PublishService(context.Background(), db, vault, user, id, plan)
		if e != nil {
			log.Fatal(e)
		}
		json.NewEncoder(os.Stdout).Encode(result)
		return
	}
	engine, err := operations.New(ctx, db)
	if err != nil {
		log.Fatal(err)
	}
	server.RunProviderSync(context.Background(), db, vault)
	go monitor.Run(context.Background(), db, vault)
	go server.PurgeChats(context.Background(), db)
	go server.FollowInterventions(context.Background(), db)
	web, err := fs.Sub(pilot.Assets, pilot.WebRoot)
	if err != nil {
		log.Fatal(err)
	}
	hub, rpc, err := agents.New(db, "/state/ca.json")
	if err != nil {
		log.Fatal(err)
	}
	server.ConfigureDeployments(db, engine, hub, vault)
	archive, err := logs.OpenArchive(context.Background(), os.Getenv("PILOT_VICTORIALOGS_URL"))
	if err != nil {
		log.Fatal(err)
	}
	if archive != nil {
		hub.LogsBroker = logs.New(archive)
	}
	engine.RecoveryLogs = server.RecoveryLogs(hub.LogsBroker)
	if err = engine.Start(context.Background()); err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", ":8091")
	if err != nil {
		log.Fatal(err)
	}
	go func() { log.Fatal(rpc.Serve(listener)) }()
	s := http.Server{Addr: ":8090", Handler: server.Router(db, web, hub, engine, vault), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	log.Print("Pilot in ascolto su :8090")
	log.Fatal(s.ListenAndServe())
}
