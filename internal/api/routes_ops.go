package api

import (
	"sync"

	"github.com/go-chi/chi/v5"

	"github.com/LTAGROUP/wrentv/internal/arr"
	"github.com/LTAGROUP/wrentv/internal/backup"
	"github.com/LTAGROUP/wrentv/internal/health"
	"github.com/LTAGROUP/wrentv/internal/logbuf"
	"github.com/LTAGROUP/wrentv/internal/maintenance"
	"github.com/LTAGROUP/wrentv/internal/notify"
)

// Console is what the console's upkeep pages work with. main sets Logs and
// Restart; the rest is made on first use (see ops).
type Console struct {
	Logs *logbuf.Buffer
	// Restart stops the server so that its service manager or Docker starts
	// it again. Nil where nothing would.
	Restart func()

	once    sync.Once
	health  *health.Monitor
	backups *backup.Service
	tasks   *maintenance.Registry
	notify  *notify.Service
	arr     *arr.Service

	cacheMu sync.Mutex
	cache   cacheSizes

	restartMu     sync.Mutex
	restartCancel func() // set while a restart waits for viewers to finish
}

// routesOpsAdmin are the console's routes for problems, logs, audit, notifications, backups, maintenance, API keys, integrations; adminOnly already applies.
func (s *Server) routesOpsAdmin(r chi.Router) {
	r.Get("/api/admin/health", s.handleAdminHealth)
	r.Get("/api/admin/overview", s.handleOverview)

	r.Get("/api/admin/problems", s.handleProblems)
	r.Get("/api/admin/problems/{id}", s.handleProblem)
	r.Patch("/api/admin/problems/{id}", s.handleUpdateProblem)
	r.Get("/api/admin/events", s.handleServerEvents)
	r.Get("/api/admin/audit", s.handleAudit)
	r.Get("/api/admin/support", s.handleSupport)
	r.Get("/api/admin/logs", s.handleLogs)
	r.Get("/api/admin/logs/download", s.handleLogDownload)
	r.Put("/api/admin/logs/level", s.handleLogLevel)

	r.Get("/api/admin/backups", s.handleBackups)
	r.Post("/api/admin/backups", s.handleCreateBackup)
	r.Post("/api/admin/backups/upload", s.handleUploadBackup)
	r.Post("/api/admin/backups/undo", s.handleUndoRestore)
	r.Delete("/api/admin/backups/pending", s.handleCancelRestore)
	r.Get("/api/admin/backups/{name}/download", s.handleDownloadBackup)
	r.Post("/api/admin/backups/{name}/restore", s.handleRestoreBackup)
	r.Delete("/api/admin/backups/{name}", s.handleDeleteBackup)
	r.Get("/api/admin/restart", s.handleRestartStatus)
	r.Post("/api/admin/restart", s.handleRestart)
	r.Delete("/api/admin/restart", s.handleCancelRestart)

	r.Get("/api/admin/cache", s.handleCache)
	r.Post("/api/admin/cache/{kind}/clear", s.handleClearCache)

	r.Get("/api/admin/maintenance", s.handleMaintenance)
	r.Patch("/api/admin/maintenance", s.handlePatchMaintenance)
	r.Post("/api/admin/maintenance/{task}/run", s.handleRunTask)

	r.Get("/api/admin/notifications", s.handleChannels)
	r.Post("/api/admin/notifications", s.handleCreateChannel)
	r.Get("/api/admin/notifications/log", s.handleNotificationLog)
	r.Get("/api/admin/notifications/events", s.handleNotificationKinds)
	r.Patch("/api/admin/notifications/{id}", s.handleUpdateChannel)
	r.Delete("/api/admin/notifications/{id}", s.handleDeleteChannel)
	r.Post("/api/admin/notifications/{id}/test", s.handleTestChannel)

	r.Get("/api/admin/apikeys", s.handleAPIKeys)
	r.Post("/api/admin/apikeys", s.handleCreateAPIKey)
	r.Delete("/api/admin/apikeys/{id}", s.handleDeleteAPIKey)

	r.Get("/api/admin/integrations", s.handleIntegrations)
	r.Post("/api/admin/integrations", s.handleCreateIntegration)
	r.Get("/api/admin/integrations/overview", s.handleIntegrationOverview)
	r.Post("/api/admin/integrations/test", s.handleTestNewIntegration)
	r.Patch("/api/admin/integrations/{id}", s.handleUpdateIntegration)
	r.Delete("/api/admin/integrations/{id}", s.handleDeleteIntegration)
	r.Post("/api/admin/integrations/{id}/test", s.handleTestIntegration)
	r.Get("/api/admin/integrations/{id}/options", s.handleIntegrationOptions)
	r.Post("/api/admin/integrations/{id}/add", s.handleIntegrationAdd)
}

// routesOpsUser are the same area's routes any signed-in viewer may call.
func (s *Server) routesOpsUser(r chi.Router) {}
