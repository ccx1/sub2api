package service

func ProvideExclusiveExpiryWorker(service *ExclusiveHostingService) *ExclusiveExpiryWorker {
	w := NewExclusiveExpiryWorker(service)
	w.Start()
	return w
}
