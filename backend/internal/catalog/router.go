package catalog

import (
	"github.com/gofiber/fiber/v3"
	"github.com/nusantara-supermart/backend/pkg/config"
	"github.com/nusantara-supermart/backend/pkg/middleware"
)

func RegisterRoutes(api fiber.Router, h *Handler, cfg *config.Config) {
	cat := api.Group("/catalog")

	cat.Get("/products", h.ListProducts)
	cat.Get("/products/:id", h.GetProduct)
	cat.Get("/products/:id/reviews", h.GetReviews)
	cat.Get("/categories", h.GetCategories)
	cat.Get("/brands", h.GetBrands)

	cat.Post("/products/:id/reviews", middleware.GatewayIdentityRequired(), h.AddReview)

	admin := cat.Group("", middleware.GatewayIdentityRequired(), middleware.RolesRequired("SUPER_ADMIN"))
	admin.Post("/products", h.CreateProduct)
	admin.Put("/products/:id", h.UpdateProduct)
	admin.Delete("/products/:id", h.DeleteProduct)
	admin.Post("/categories", h.CreateCategory)
	admin.Post("/brands", h.CreateBrand)
}
