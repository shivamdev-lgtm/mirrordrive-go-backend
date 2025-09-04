package models

type EmailTemplate string

const (
	WelcomeEmailTemplate  EmailTemplate = "welcome.html"
	TaskCompletedTemplate EmailTemplate = "task_completed.html"
)

type EmailContentType string

const (
	EmailContentTypeHTML EmailContentType = "text/html"
	EmailContentTypeText EmailContentType = "text/plain"
)

type CommonEmailData struct {
	AppName         string `json:"AppName"`
	Year            int    `json:"Year"`
	FrontendBaseURL string `json:"FrontendBaseURL"`
	SupportEmail    string `json:"SupportEmail"`
}

type WelcomeEmailData struct {
	*CommonEmailData
	Name         string `json:"Name"`
	DashboardURL string `json:"DashboardURL"`
}

type TaskCompletedEmailData struct {
	*CommonEmailData
	Name       string `json:"Name"`
	TaskLink   string `json:"TaskLink"`
	UploadLink string `json:"UploadLink"`
}

const (
	EmailFrontendTaskDetailsPath string = "/task/%s"
)
