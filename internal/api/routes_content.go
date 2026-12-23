package api

import "github.com/go-chi/chi/v5"

// routesContentAdmin are the console's routes for calendar, collections, home screens; adminOnly already applies.
func (s *Server) routesContentAdmin(r chi.Router) {
	r.Get("/api/admin/calendar", s.handleAdminCalendar)
	r.Get("/api/admin/collections", s.handleAdminCollections)
	r.Get("/api/admin/collections/templates", s.handleCollectionTemplates)
	r.Post("/api/admin/collections/preview", s.handleCollectionPreview)
	r.Get("/api/admin/layouts/{scope}", s.handleAdminLayout)
	r.Put("/api/admin/layouts/{scope}", s.handleAdminSetLayout)
	r.Delete("/api/admin/layouts/{scope}", s.handleAdminResetLayout)
	r.Get("/api/admin/layouts/{scope}/preview", s.handlePreviewLayout)
	r.Post("/api/admin/layouts/{scope}/preview", s.handlePreviewLayout)
	r.Post("/api/admin/layouts/{scope}/copy", s.handleCopyLayout)
	r.Get("/api/admin/collections/people", s.handleSearchPeople)
}

// routesContentUser are the same area's routes any signed-in viewer may call.
func (s *Server) routesContentUser(r chi.Router) {}
