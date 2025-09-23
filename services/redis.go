package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

type CacheService interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key string, value any) error
	Delete(ctx context.Context, key string) error
	EnqueueTask(ctx context.Context, task models.Task) error
	DequeueTask(ctx context.Context, count int64, workerID string, consumerID string) ([]models.Task, error)
	AcknowledgeTask(ctx context.Context, workerID string, messageIDs ...string) error
	SaveStatus(ctx context.Context, status *models.Status) error
	GetStatus(ctx context.Context, taskID string) (*models.Status, error)
	SubscribeToStatusUpdates(ctx context.Context, taskID string) (chan *models.Status, error)
	DeleteStatusKeys(ctx context.Context, ids ...string) error
	SaveDriveFiles(ctx context.Context, taskID string, files []models.DriveItem) error
	GetDriveFiles(ctx context.Context, taskID string) ([]models.DriveItem, error)
}

type RedisCacheService struct {
	client *redis.Client
	// readGroup redis.XRead
}

var (
	ErrGetStatusCacheFailed       = errors.New("failed to get status from cache")
	ErrSaveStatusCacheFailed      = errors.New("failed to save status to cache")
	ErrEnqueueTaskCacheFailed     = errors.New("failed to enqueue task")
	ErrDequeueTaskCacheFailed     = errors.New("failed to dequeue task")
	ErrAcknowledgeTaskCacheFailed = errors.New("failed to acknowledge task")
)

func NewRedisCacheService(ctx context.Context, client *redis.Client) *RedisCacheService {
	_, err := client.XGroupCreateMkStream(ctx, string(models.TaskStream), "mirror_group", "$").Result()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		slog.ErrorContext(ctx, "could not create group", slog.Any("error", err.Error()))
		return nil
	}

	return &RedisCacheService{client: client}
}

func (r *RedisCacheService) Get(ctx context.Context, key string) (string, error) {
	val, err := r.client.Get(ctx, key).Result()
	if err != nil {
		slog.ErrorContext(ctx, "Error getting value from redis", slog.Any("error", err.Error()))
		return "", err
	}

	return val, nil
}

func (r *RedisCacheService) Set(ctx context.Context, key string, value any) error {
	err := r.client.Set(ctx, key, value, 0).Err()
	if err != nil {
		slog.ErrorContext(ctx, "Error setting value in redis", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (r *RedisCacheService) Delete(ctx context.Context, key string) error {
	err := r.client.Del(ctx, key).Err()
	if err != nil {
		slog.ErrorContext(ctx, "Error deleting value from redis", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (r *RedisCacheService) SaveStatus(ctx context.Context, status *models.Status) error {
	err := r.client.HSet(ctx, "status:"+status.TaskID, status.ToPartialJSON()).Err() // expire tasks in 1 day
	if err != nil {
		slog.ErrorContext(ctx, "Error saving status to redis", slog.Any("error", err.Error()))
		return ErrSaveStatusCacheFailed
	}

	if err = r.client.Publish(ctx, fmt.Sprintf("status_updates:%s", status.TaskID), nil).Err(); err != nil {
		slog.ErrorContext(ctx, "Error publishing status update", slog.Any("error", err.Error()))
		// no need to return an error as this is not critical
	}

	if err = r.client.Expire(ctx, "status:"+status.TaskID, 24*time.Hour).Err(); err != nil {
		// no need to return an error as this will be done multiple times, so further attempts will reset the expiry
		slog.ErrorContext(ctx, "Error setting expiry for status in redis", slog.Any("error", err.Error()))
	}

	return nil
}

func (r *RedisCacheService) DeleteStatusKeys(ctx context.Context, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}

	var keys []string
	for _, id := range ids {
		keys = append(keys, "status:"+id)
	}

	err := r.client.Del(ctx, keys...).Err()
	if err != nil {
		slog.ErrorContext(ctx, "Error deleting keys from redis", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (r *RedisCacheService) SubscribeToStatusUpdates(ctx context.Context, taskID string) (chan *models.Status, error) {
	pubsub := r.client.Subscribe(ctx, fmt.Sprintf("status_updates:%s", taskID))
	ch := make(chan *models.Status)

	go func() {
		defer close(ch)
		for range pubsub.Channel() {
			status, err := r.GetStatus(ctx, taskID)
			if err != nil {
				slog.ErrorContext(ctx, "Failed to get status from cache", slog.String("task_id", taskID), slog.String("error", err.Error()))
				continue
			}
			if status == nil {
				slog.WarnContext(ctx, "No status found in cache", slog.String("task_id", taskID))
				continue
			}
			select {
			case <-ctx.Done():
				return
			case ch <- status:
			}
		}
	}()

	return ch, nil
}

func (r *RedisCacheService) GetStatus(ctx context.Context, taskID string) (*models.Status, error) {
	result, err := r.client.HGetAll(ctx, "status:"+taskID).Result()
	if err != nil {
		slog.ErrorContext(ctx, "Error getting status from redis", slog.Any("error", err.Error()))
		return nil, ErrGetStatusCacheFailed
	}

	if len(result) == 0 {
		return nil, nil
	}

	status, err := models.NewStatusFromJSON(result)
	if err != nil {
		slog.ErrorContext(ctx, "Error unmarshaling status", slog.Any("error", err.Error()))
		return nil, ErrGetStatusCacheFailed
	}

	return status, nil
}

func (r *RedisCacheService) EnqueueTask(ctx context.Context, task models.Task) error {
	_, err := r.client.XAdd(ctx, &redis.XAddArgs{
		Stream: string(models.TaskStream),
		Values: task.JSON(),
	}).Result()
	if err != nil {
		slog.ErrorContext(ctx, "Error adding task to stream", slog.Any("error", err.Error()))
		return ErrEnqueueTaskCacheFailed
	}

	return nil
}

func (r *RedisCacheService) DequeueTask(ctx context.Context, count int64, groupID string, consumerID string) ([]models.Task, error) {
	res, err := r.client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    groupID,
		Consumer: consumerID,
		Streams:  []string{string(models.TaskStream), ">"},
		Count:    count,
		Block:    5 * time.Second,
	}).Result()

	if err != nil && err != redis.Nil {
		slog.ErrorContext(ctx, "Error reading from stream", slog.Any("error", err.Error()))
		return nil, ErrDequeueTaskCacheFailed
	}

	var tasks []models.Task

	for _, stream := range res {
		for _, message := range stream.Messages {
			task := models.NewTaskFromJSON(message.Values)
			task.QueueID = message.ID
			tasks = append(tasks, task)
		}
	}
	return tasks, nil
}

func (r *RedisCacheService) AcknowledgeTask(ctx context.Context, groupID string, messageIDs ...string) error {
	_, err := r.client.XAck(ctx, string(models.TaskStream), groupID, messageIDs...).Result()
	if err != nil {
		slog.ErrorContext(ctx, "Error acknowledging message", slog.Any("error", err.Error()))
		return ErrAcknowledgeTaskCacheFailed
	}

	return nil
}

func (r *RedisCacheService) SaveDriveFiles(ctx context.Context, taskID string, files []models.DriveItem) error {
	data, err := json.Marshal(files)
	if err != nil {
		slog.ErrorContext(ctx, "Error marshaling drive files", slog.Any("error", err.Error()))
		return err
	}

	err = r.client.Set(ctx, "drive_files:"+taskID, data, 24*time.Hour).Err()
	if err != nil {
		slog.ErrorContext(ctx, "Error saving drive files to redis", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (r *RedisCacheService) GetDriveFiles(ctx context.Context, taskID string) ([]models.DriveItem, error) {
	data, err := r.client.Get(ctx, "drive_files:"+taskID).Result()
	if err != nil {
		if err == redis.Nil {
			return nil, nil
		}
		slog.ErrorContext(ctx, "Error getting drive files from redis", slog.Any("error", err.Error()))
		return nil, err
	}

	var files []models.DriveItem
	err = json.Unmarshal([]byte(data), &files)
	if err != nil {
		slog.ErrorContext(ctx, "Error unmarshaling drive files", slog.Any("error", err.Error()))
		return nil, err
	}

	return files, nil
}
