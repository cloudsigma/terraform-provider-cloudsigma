package provider

import "github.com/cloudsigma/terraform-provider-cloudsigma/internal/cloudsigmaapi"

type authMode uint8

const (
	authBasic authMode = iota + 1
	authToken
)

// ProviderClients is the configured API client shared by resources and data sources.
type ProviderClients struct {
	Native *cloudsigmaapi.Client
	Auth   authMode
}
