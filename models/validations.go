package models

import (
	"net/url"

	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/shivamdev-lgtm/go-mirror/utils"
)

// custom validator for URL or magnet
func LinkValidator(fl validator.FieldLevel) bool {
	val := fl.Field().String()

	// Magnet link regex (basic check)
	if utils.IsMagnetLink(val) {
		return true
	}

	// Try parsing as a normal URL
	u, err := url.ParseRequestURI(val)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "ftp") {
		return true
	}

	return false
}

// custom validator for URL or magnet
func MagnetValidator(fl validator.FieldLevel) bool {
	val := fl.Field().String()

	return utils.IsMagnetLink(val)
}

func InitValidations() {
	// Register custom validation
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterValidation("link", LinkValidator)
		v.RegisterValidation("magnet", MagnetValidator)
	}
}
