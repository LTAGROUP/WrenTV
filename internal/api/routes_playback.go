package api

import "github.com/go-chi/chi/v5"

// routesPlaybackAdmin are the console's routes for attempts, experience, devices, viewer rules; adminOnly already applies.
func (s *Server) routesPlaybackAdmin(r chi.Router) {
	r.Get("/api/admin/livetv/channels", s.handleLiveTVChannels)
	r.Get("/api/admin/livetv/guide-channels", s.handleLiveTVGuideChannels)
	r.Get("/api/admin/attempts", s.handleAttempts)
	r.Get("/api/admin/attempts/{id}", s.handleAttempt)
	r.Post("/api/admin/attempts/{id}/bad-release", s.handleBadRelease)
	r.Get("/api/admin/experience", s.handleExperience)
	r.Get("/api/admin/playback", s.handlePlayback)
	r.Post("/api/admin/playback/test-encoders", s.handleTestEncoders)
	r.Patch("/api/admin/playback/devices/{id}", s.handlePatchDevice)
	r.Get("/api/admin/viewers/{id}/rules", s.handleGetRules)
	r.Put("/api/admin/viewers/{id}/rules", s.handleSetRules)
	r.Get("/api/admin/viewers/{id}/devices", s.handleViewerDevices)
	r.Delete("/api/admin/viewers/{id}/devices/{device}", s.handleForgetDevice)
	r.Get("/api/admin/viewers/{id}/usage", s.handleViewerUsage)
}

// routesPlaybackUser are the same area's routes any signed-in viewer may call.
func (s *Server) routesPlaybackUser(r chi.Router) {}
