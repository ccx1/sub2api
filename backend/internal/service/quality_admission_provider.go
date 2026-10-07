package service

func ProvideQualityAdmissionService(deps QualityAdmissionDependencies) *QualityAdmissionService {
	svc := NewQualityAdmissionService(deps)
	svc.Start()
	return svc
}
