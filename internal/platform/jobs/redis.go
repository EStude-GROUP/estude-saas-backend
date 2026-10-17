package jobs

import (
	"errors"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"time"
)

func Redis(address string) (*redis.Client, asynq.RedisConnOpt, error) {
	options, err := redis.ParseURL(address)
	if err != nil {
		return nil, nil, errors.New("invalid Redis configuration")
	}
	queue, err := asynq.ParseRedisURI(address)
	if err != nil {
		return nil, nil, errors.New("invalid Redis configuration")
	}
	options.DialTimeout = 2 * time.Second
	options.ReadTimeout = time.Second
	options.WriteTimeout = time.Second
	if opt, ok := queue.(asynq.RedisClientOpt); ok {
		opt.DialTimeout = 2 * time.Second
		opt.ReadTimeout = time.Second
		opt.WriteTimeout = time.Second
		queue = opt
	}
	return redis.NewClient(options), queue, nil
}
