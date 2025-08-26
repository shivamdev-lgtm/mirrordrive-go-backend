package services

import (
	"context"
	"log/slog"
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
}

type RedisCacheService struct {
	client *redis.Client
	// readGroup redis.XRead
}

func NewRedisCacheService(client *redis.Client) *RedisCacheService {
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

func (r *RedisCacheService) EnqueueTask(ctx context.Context, task models.Task) error {
	_, err := r.client.XAdd(ctx, &redis.XAddArgs{
		Stream: string(models.TaskStream),
		Values: task.JSON(),
	}).Result()
	if err != nil {
		slog.ErrorContext(ctx, "Error adding task to stream", slog.Any("error", err.Error()))
		return err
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
		return nil, err
	}

	var tasks []models.Task

	for _, stream := range res {
		for _, message := range stream.Messages {
			task := models.FromJSON(message.Values)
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
		return err
	}

	return nil
}
