package inventory

import (
	"context"
	"log"

	"github.com/nusantara-supermart/backend/proto/inventorypb"
)

type GRPCServer struct {
	inventorypb.UnimplementedInventoryServiceServer
	Repo Repository
}

// CheckAndLockStock mengimplementasikan komunikasi gRPC sinkron dari Order Service
func (s *GRPCServer) CheckAndLockStock(ctx context.Context, req *inventorypb.StockRequest) (*inventorypb.StockResponse, error) {
	log.Printf("[gRPC Server] Menerima validasi stok untuk ProductID: %s, Qty: %d, OrderID: %s",
		req.ProductId, req.Quantity, req.OrderId)

	// Tentukan ID gudang (warehouse) default untuk pengujian
	warehouseID := "default-warehouse-id"

	// Memanggil fungsi ReserveStock yang ada di repository.go
	err := s.Repo.ReserveStock(req.ProductId, warehouseID, req.OrderId, int(req.Quantity))
	if err != nil {
		log.Printf("[gRPC Server] Gagal mengunci stok: %v", err)
		return &inventorypb.StockResponse{
			Success:        false,
			Message:        "Gagal mengunci stok: " + err.Error(),
			RemainingStock: 0,
		}, nil
	}

	log.Printf("[gRPC Server] Berhasil mengunci stok untuk ProductID: %s", req.ProductId)

	return &inventorypb.StockResponse{
		Success:        true,
		Message:        "Stok berhasil divalidasi dan dikunci",
		RemainingStock: 0,
	}, nil
}
