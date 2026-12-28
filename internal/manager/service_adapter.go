package manager

import "github.com/heihei0299/mihomo-manage/internal/service"

// OSServiceManager is the production service adapter behind the manager's
// service role contracts. Platform mechanics live in internal/service.
type OSServiceManager = service.Manager

func NewOSServiceManager(cmd CommandRunner) *OSServiceManager {
	return service.NewManager(cmd)
}

var (
	_ ServiceRuntime   = (*OSServiceManager)(nil)
	_ LifecycleService = (*OSServiceManager)(nil)
)
