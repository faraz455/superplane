package grpc

import (
	"context"

	healthactions "github.com/superplanehq/superplane/pkg/grpc/actions/admin/health"
	pb "github.com/superplanehq/superplane/pkg/protos/admin/health"
)

type AdminHealthService struct {
	pb.UnimplementedInstallationHealthServer
}

func NewAdminHealthService() *AdminHealthService {
	return &AdminHealthService{}
}

func (s *AdminHealthService) GetInstallationHealth(ctx context.Context, _ *pb.GetInstallationHealthRequest) (*pb.GetInstallationHealthResponse, error) {
	return healthactions.GetInstallationHealth(ctx)
}
