package models

type ShareMirrorToUserRequest struct {
	TaskID          string `json:"task_id" binding:"omitempty,uuid"`
	TargetUserEmail string `json:"target_user_email" binding:"required,email"`
}
