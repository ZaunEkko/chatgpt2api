package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ZaunEkko/chatgpt2api/internal/config"
	"github.com/ZaunEkko/chatgpt2api/internal/handler"
	"github.com/ZaunEkko/chatgpt2api/internal/repository"
	"github.com/ZaunEkko/chatgpt2api/internal/service"
	"github.com/ZaunEkko/chatgpt2api/internal/update"
	"github.com/gin-gonic/gin"
)

//go:embed web/dist VERSION CHANGELOG.md config.example.yaml
var bundle embed.FS

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	raw, _ := bundle.ReadFile("VERSION")
	version := strings.TrimSpace(string(raw))
	manager := update.New("updates", version)
	if len(os.Args) == 1 {
		if err := manager.Supervise(ctx); err != nil {
			log.Fatal(err)
		}
		return 0
	}
	if os.Args[1] != "serve" {
		log.Fatal("无效命令")
	}
	if expected := os.Getenv("CHATGPT2API_EXPECTED_VERSION"); expected != "" && version != expected {
		log.Fatal("程序版本与发布版本不一致")
	}
	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Fatal(err)
	}
	cfg.Version = version
	repo, err := repository.Open(cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer repo.Close()
	proxyService := service.NewProxyService(cfg)
	accountService := service.NewAccountService(repo, proxyService)
	imageService := service.NewImageService(repo, cfg)
	logService := service.NewLogService(repo)
	conversationService := service.NewConversationService(repo, imageService)
	catalogService := service.NewCatalogService(accountService, proxyService, cfg)
	aiService := service.NewAIService(accountService, catalogService, imageService, logService, proxyService, cfg)
	audioService := service.NewAudioService(accountService, logService, proxyService, cfg)
	authService := service.NewAuthService(repo, cfg.APIKey)
	taskService := service.NewTaskService(repo, aiService, cfg)
	authHandler := handler.NewAuthHandler(authService, cfg.Version)
	sample, err := bundle.ReadFile("config.example.yaml")
	if err != nil {
		log.Fatal(err)
	}
	recommended, err := config.Recommended(sample)
	if err != nil {
		log.Fatal(err)
	}
	systemHandler := handler.NewSystemHandler(cfg, proxyService, catalogService, recommended)
	engine := gin.New()
	engine.Use(gin.Recovery(), handler.CORS, handler.LimitBody(cfg))
	authHandler.RegisterLogin(engine)
	systemHandler.RegisterVersion(engine)
	engine.GET("/changelog", func(c *gin.Context) {
		body, _ := bundle.ReadFile("CHANGELOG.md")
		c.Data(200, "text/plain; charset=utf-8", body)
	})
	imageHandler := handler.NewImageHandler(imageService)

	taskHandler := handler.NewTaskHandler(taskService)
	identity := handler.Identity(authService)
	api := engine.Group("/api", identity, handler.Studio(authService))
	imageHandler.RegisterAssets(engine, engine.Group("/api", identity, handler.PublicAPI), authService)
	handler.NewConversationHandler(conversationService).RegisterRoutes(api)
	taskHandler.RegisterRoutes(api)
	admin := engine.Group("/api", identity, handler.Admin)
	handler.NewAccountHandler(accountService).RegisterRoutes(admin)
	var restart atomic.Bool
	handler.RegisterUpdates(admin, manager, func() { restart.Store(true); stop() })
	authHandler.RegisterRoutes(admin)
	systemHandler.RegisterRoutes(admin)
	handler.NewOAuthHandler(service.NewOAuthService(proxyService), accountService).RegisterRoutes(admin)
	handler.NewSourceHandler(service.NewSourceService(repo, accountService, proxyService)).RegisterRoutes(admin)
	imageHandler.RegisterRoutes(admin)
	handler.NewLogHandler(logService).RegisterRoutes(admin)
	handler.NewOverviewHandler(service.NewOverviewService(repo)).RegisterRoutes(admin)
	v1 := engine.Group("/v1", identity, handler.PublicAPI)
	catalogHandler := handler.NewCatalogHandler(catalogService, cfg)
	catalogHandler.RegisterRoutes(v1)
	catalogHandler.RegisterAdmin(admin)
	aiHandler := handler.NewAIHandler(aiService, logService, conversationService)
	audioHandler := handler.NewAudioHandler(audioService, logService)
	aiHandler.RegisterRoutes(v1)
	audioHandler.RegisterRoutes(v1)
	handler.RegisterStudio(api, catalogHandler, aiHandler, audioHandler)
	web, _ := fs.Sub(bundle, "web/dist")
	engine.NoRoute(handler.Static(web))
	if err := repo.FailRunningTasks(ctx, time.Now().UTC()); err != nil {
		log.Fatal(err)
	}
	if err := repo.ResetAccountImageInflight(ctx); err != nil {
		log.Fatal(err)
	}
	if err := repo.ResetImageReservations(ctx); err != nil {
		log.Fatal(err)
	}

	scheduler := service.NewScheduler(accountService, imageService, taskService, logService, cfg)
	scheduler.Run(ctx)
	go catalogService.Snapshot(ctx, false)
	server := &http.Server{Addr: net.JoinHostPort(cfg.Bind, cfg.Port), Handler: engine, ReadHeaderTimeout: 10 * time.Second}
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		log.Fatal(err)
	}
	if ready := os.Getenv("CHATGPT2API_READY_FILE"); ready != "" {
		if err = os.WriteFile(ready, []byte(cfg.Version), 0600); err != nil {
			log.Fatal(err)
		}
	}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	if err = server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}

	<-drained
	if restart.Load() {
		return update.RestartCode
	}
	return 0
}
