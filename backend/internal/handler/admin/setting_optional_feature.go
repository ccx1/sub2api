package admin

func keepOptionalFeature(value *bool, previous bool) bool {
	if value == nil {
		return previous
	}
	return *value
}
