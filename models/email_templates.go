package models

type EmailTemplate string

const (
	WelcomeEmailTemplate EmailTemplate = "welcome.html"
)

type EmailContentType string

const (
	EmailContentTypeHTML EmailContentType = "text/html"
	EmailContentTypeText EmailContentType = "text/plain"
)

type CommonEmailData struct {
	AppName string `json:"AppName"`
	Year    string `json:"Year"`
}

type WelcomeEmailData struct {
	CommonEmailData
	Name         string `json:"Name"`
	DashboardURL string `json:"DashboardURL"`
}
