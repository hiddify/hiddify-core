package hcore

// ResetConnections closes the connections of the running engine, to its servers and of the apps, as a change of the
// network does: they are made again. Nothing happens without an engine.
func ResetConnections() {
	service := static.startedService.Load()
	if service == nil {
		return
	}
	if instance := service.Instance(); instance != nil {
		instance.Box().Network().ResetNetwork(instance.Context())
	}
}
