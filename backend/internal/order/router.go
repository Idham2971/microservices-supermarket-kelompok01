package order

import (
	"github.com/gofiber/fiber/v3"
	"github.com/nusantara-supermart/backend/pkg/config"
	"github.com/nusantara-supermart/backend/pkg/middleware"
)

func RegisterRoutes(api fiber.Router, h *Handler, cfg *config.Config) {
	orders := api.Group("/orders", middleware.GatewayIdentityRequired())

	orders.Get("/statuses", h.GetStatuses)
	orders.Get("/cart", h.GetCart)
	orders.Post("/cart", h.AddToCart)
	orders.Put("/cart/:id", h.UpdateCartItem)
	orders.Delete("/cart/:id", h.RemoveCartItem)

	orders.Post("/checkout", h.Checkout)
	orders.Get("/", h.GetOrders)
	orders.Get("/:id", h.GetOrderByID)
	orders.Patch("/:id/status", middleware.RolesRequired("SUPER_ADMIN", "WAREHOUSE_STAFF"), h.UpdateOrderStatus)
	orders.Post("/:id/cancel", h.CancelOrder)
	orders.Post("/:id/notes", h.AddOrderNote)
}
