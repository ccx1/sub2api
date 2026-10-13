package service

func (s *SettingService) SetVM2APIService(runtime *VM2APIService) { s.vm2api = runtime }

func (s *SettingService) VM2APIService() *VM2APIService {
	if s == nil {
		return nil
	}
	return s.vm2api
}
