package api

import "github.com/go-chi/chi/v5"

// routesSourcesAdmin are the console's routes for source status and tests, releases, quality profiles; adminOnly already applies.
func (s *Server) routesSourcesAdmin(r chi.Router) {
	r.Get("/api/admin/sources", s.handleSources)
	r.Post("/api/admin/sources", s.handleAddSource)
	r.Get("/api/admin/sources/stats", s.handleSourceStats)
	r.Put("/api/admin/sources/order", s.handleOrderSources)
	r.Patch("/api/admin/sources/{id}", s.handleEditSource)
	r.Delete("/api/admin/sources/{id}", s.handleDeleteSource)
	r.Post("/api/admin/sources/{id}/test", s.handleTestSource)
	r.Post("/api/admin/sources/{id}/speed", s.handleSpeedSource)
	r.Post("/api/admin/sources/{id}/pause", s.handlePauseSource)
	r.Post("/api/admin/sources/{id}/resume", s.handleResumeSource)

	r.Get("/api/admin/releases/history", s.handleReleaseHistory)
	r.Get("/api/admin/releases/history/{id}", s.handleReleaseLookup)
	r.Get("/api/admin/releases/blocked", s.handleBlocked)
	r.Post("/api/admin/releases/blocked", s.handleBlockRelease)
	r.Delete("/api/admin/releases/blocked", s.handleUnblockRelease)
	r.Get("/api/admin/releases/pinned", s.handlePinned)
	r.Put("/api/admin/releases/pinned", s.handlePin)
	r.Delete("/api/admin/releases/pinned", s.handleUnpin)
	r.Get("/api/admin/releases/profiles", s.handleProfiles)
	r.Post("/api/admin/releases/profiles", s.handleAddProfile)
	r.Patch("/api/admin/releases/profiles/{id}", s.handleEditProfile)
	r.Delete("/api/admin/releases/profiles/{id}", s.handleDeleteProfile)
	r.Post("/api/admin/releases/simulate", s.handleSimulate)
}

// routesSourcesUser are the same area's routes any signed-in viewer may call.
func (s *Server) routesSourcesUser(r chi.Router) {
	r.Post("/api/items/{id}/find-versions", s.handleFindVersions)
}
