package hardware

import "context"

// Checker is the local seam consumed by the application layer. It intentionally
// exposes only Test Connection and a read-only Run operation; no transport
// client, arbitrary endpoint, SQL, shell, or remediation method is part of it.
type Checker interface {
	TestConnection(context.Context) ConnectionResult
	Run(context.Context) HardwareResult
}

func (a *RedfishAdapter) Run(ctx context.Context) HardwareResult { return a.Check(ctx) }
func (a *ONTAPAdapter) Run(ctx context.Context) HardwareResult   { return a.Check(ctx) }
func (a *LenovoAdapter) Run(ctx context.Context) HardwareResult  { return a.Check(ctx) }
func (a *PrimeraAdapter) Run(ctx context.Context) HardwareResult { return a.Check(ctx) }
func (a *ILOMAdapter) Run(ctx context.Context) HardwareResult    { return a.Check(ctx) }
func (a *FabricAdapter) Run(ctx context.Context) HardwareResult  { return a.Check(ctx) }

var (
	_ Checker       = (*RedfishAdapter)(nil)
	_ Checker       = (*ONTAPAdapter)(nil)
	_ Checker       = (*LenovoAdapter)(nil)
	_ Checker       = (*PrimeraAdapter)(nil)
	_ Checker       = (*ILOMAdapter)(nil)
	_ Checker       = (*FabricAdapter)(nil)
	_ FabricSSHPort = (*NativeFabricOSSSHPort)(nil)
)
