// Command server runs the SOLVANTA backend API. Configuration is read from
// environment ("PORT", "ADDR", "SECRET", "ALLOWED_ORIGINS", "TRUSTED_PROXIES", "ENV",
// "POSTGRES_DSN", "SEED"). Storage defaults to the in-memory development store
// (seeded together with the client app); setting POSTGRES_DSN switches to the
// PostgreSQL-backed store (schema applied at boot).
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/billing"
	"solvanta/backend/internal/httpapi"
	"solvanta/backend/internal/objects"
	"solvanta/backend/internal/payments"
	"solvanta/backend/internal/store"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		// Loopback by default. The API carries school records and boots with
		// seeded demo accounts, so a laptop on shared Wi-Fi should not offer it
		// to the network without meaning to. The emulator's `adb reverse` and
		// the parity suite both reach it at 127.0.0.1; the Docker image sets
		// ADDR=:8080 explicitly, and any real deployment should too.
		addr = "127.0.0.1:" + firstNonEmpty(os.Getenv("PORT"), "8080")
	}
	cfg := httpapi.Config{
		Secret:     os.Getenv("SECRET"),
		Production: os.Getenv("ENV") == "production",
	}
	cfg.AllowedOrigins = splitList(os.Getenv("ALLOWED_ORIGINS"))
	cfg.TrustedProxies = splitList(os.Getenv("TRUSTED_PROXIES"))
	cfg.MetricsToken = os.Getenv("METRICS_TOKEN")

	// Every school gets a store of its own (store.Tenants): a PostgreSQL
	// schema each in production, or an in-memory store each for development.
	var tenants store.Tenants
	// Platform billing data is shared by every school and must survive a
	// restart; with PostgreSQL it gets its own small pool in `public`.
	var platform store.Platform
	var billingStore billing.Store
	if dsn := os.Getenv("POSTGRES_DSN"); dsn != "" {
		if cfg.Production && !strings.Contains(dsn, "sslmode=require") &&
			!strings.Contains(dsn, "sslmode=verify-ca") &&
			!strings.Contains(dsn, "sslmode=verify-full") {
			log.Println("WARNING: POSTGRES_DSN does not require TLS (sslmode=require/verify-full); database traffic may be readable on the network")
		}
		log.Println("using PostgreSQL, one schema per school")
		pg, err := store.NewPostgresTenants(dsn, shouldSeed(cfg.Production))
		if err != nil {
			log.Fatalf("postgres: %v", err)
		}
		defer pg.Close()
		tenants = pg
		pp, err := store.NewPostgresPlatform(dsn)
		if err != nil {
			log.Fatalf("postgres platform: %v", err)
		}
		defer pp.Close()
		platform = pp
		bs, err := billing.NewPostgresStore(dsn)
		if err != nil {
			log.Fatalf("postgres billing: %v", err)
		}
		defer bs.Close()
		billingStore = bs
	} else {
		// In memory, a restart loses every school's records: never in
		// production.
		if cfg.Production {
			log.Fatal("POSTGRES_DSN must be set in production: the in-memory store loses all data on restart")
		}
		log.Println("using in-memory stores (set POSTGRES_DSN for persistence)")
		def := store.NewUnseeded()
		if shouldSeed(cfg.Production) {
			def = store.New()
		}
		tenants = store.NewMemoryTenants(def)
	}
	cfg.Platform = platform
	cfg.BillingStore = billingStore
	cfg.Paystack = payments.PaystackFromEnv()
	cfg.Objects = objects.FromEnv(tenants)
	if cfg.Production && os.Getenv("OBJECT_STORE_DIR") == "" && os.Getenv("OBJECT_STORE_URL") == "" {
		log.Println("WARNING: neither OBJECT_STORE_DIR nor OBJECT_STORE_URL is set; examination images are stored in PostgreSQL")
	}
	if cfg.Production && cfg.MetricsToken == "" {
		log.Println("WARNING: METRICS_TOKEN is not set; /metrics is reachable without a token. Firewall the scrape port or set METRICS_TOKEN")
	}

	// Gin's debug mode prints every route at boot and warns on each start;
	// production runs quiet unless GIN_MODE is set explicitly.
	if cfg.Production && os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}

	server, err := httpapi.NewTenantServer(tenants, cfg)
	if err != nil {
		log.Fatal(err)
	}
	if billingSchedulerEnabled(cfg.Production) {
		server.Billing().StartScheduler(context.Background(), time.Hour)
		log.Println("billing scheduler started (renewals, dunning, expiry, daily reconciliation)")
	}
	r := server.Router()

	log.Printf("SOLVANTA backend listening on %s (env=%s)", addr, envLabel(cfg))
	// Stated loudly and once at boot: which engine actually serves maths
	// content and which serves handwriting, and why. Without this a
	// deployment that meant to buy a key can run for weeks on the mock with
	// nothing in the logs to say so.
	log.Println(server.OCRStatus())
	log.Println(server.AIStatus())
	log.Println(server.SMSStatus())
	// Explicit timeouts stop a slowloris-style client from holding a
	// connection open indefinitely. The header timeout is the important one;
	// the others leave room for an 8 MB scan upload and a generated PDF.
	srv := &http.Server{
		Addr:              addr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    1 << 20,
	}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// shouldSeed decides whether to load the demo dataset at boot. Development
// seeds by default so the sample logins work out of the box (SEED=false turns
// it off). Production never seeds unless SEED is set explicitly: the seed
// creates accounts with publicly known passwords (super@solvanta.app/super123,
// admin@solvanta.app/admin123, …) and previously defaulted to ON, so any
// production box with POSTGRES_DSN set silently grew a super-admin.
func shouldSeed(production bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("SEED")))
	yes := v == "true" || v == "1" || v == "yes"
	if !production {
		no := v == "false" || v == "0" || v == "no"
		return !no
	}
	if yes {
		log.Println("WARNING: SEED=true in production - demo accounts with publicly known passwords are being created; rotate them now or unset SEED")
	}
	return yes
}

func envLabel(cfg httpapi.Config) string {
	if cfg.Production {
		return "production"
	}
	return "development"
}

// billingSchedulerEnabled decides whether this process runs the background
// renewal/reconciliation loop. Production defaults on; development defaults
// off so a laptop server does not charge anyone. BILLING_SCHEDULER=false
// disables it anywhere, and a multi-instance deployment should enable it on
// exactly one worker (overlap is idempotent but noisy).
func billingSchedulerEnabled(production bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("BILLING_SCHEDULER")))
	switch v {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	}
	return production
}

// splitList reads a comma-separated env value, dropping blanks.
func splitList(v string) []string {
	var out []string
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
