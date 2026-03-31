package mq

import (
	"context"
	"errors"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type RabbitMQ struct {
	connection *amqp.Connection
	channel    *amqp.Channel
	queueName  string
	dlqName    string
}

func NewRabbitMQ(url string, queueName string, dlqName string) (*RabbitMQ, error) {
	connection, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}
	channel, err := connection.Channel()
	if err != nil {
		_ = connection.Close()
		return nil, err
	}
	_, err = channel.QueueDeclare(
		queueName,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		_ = channel.Close()
		_ = connection.Close()
		return nil, err
	}
	if dlqName != "" {
		_, err = channel.QueueDeclare(
			dlqName,
			true,
			false,
			false,
			false,
			nil,
		)
		if err != nil {
			_ = channel.Close()
			_ = connection.Close()
			return nil, err
		}
	}
	return &RabbitMQ{connection: connection, channel: channel, queueName: queueName, dlqName: dlqName}, nil
}

func (r *RabbitMQ) PublishSettlement(orderNo string) error {
	if r == nil || r.channel == nil {
		return errors.New("rabbitmq is not initialized")
	}
	contextValue, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return r.channel.PublishWithContext(
		contextValue,
		"",
		r.queueName,
		false,
		false,
		amqp.Publishing{
			ContentType:  "text/plain",
			DeliveryMode: amqp.Persistent,
			Timestamp:    time.Now(),
			Body:         []byte(orderNo),
		},
	)
}

func (r *RabbitMQ) ConsumeSettlement(handler func(orderNo string) error) error {
	if r == nil || r.channel == nil {
		return errors.New("rabbitmq is not initialized")
	}
	messages, err := r.channel.Consume(
		r.queueName,
		"",
		false,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return err
	}
	go func() {
		for message := range messages {
			orderNo := string(message.Body)
			handlerErr := handler(orderNo)
			if handlerErr != nil {
				if r.dlqName != "" {
					_ = r.publishToQueue(r.dlqName, message.Body)
					_ = message.Ack(false)
					continue
				}
				_ = message.Nack(false, true)
				continue
			}
			_ = message.Ack(false)
		}
	}()
	return nil
}

func (r *RabbitMQ) publishToQueue(queueName string, body []byte) error {
	if r == nil || r.channel == nil {
		return errors.New("rabbitmq is not initialized")
	}
	contextValue, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return r.channel.PublishWithContext(
		contextValue,
		"",
		queueName,
		false,
		false,
		amqp.Publishing{
			ContentType:  "text/plain",
			DeliveryMode: amqp.Persistent,
			Timestamp:    time.Now(),
			Body:         body,
		},
	)
}

func (r *RabbitMQ) Close() {
	if r == nil {
		return
	}
	if r.channel != nil {
		_ = r.channel.Close()
	}
	if r.connection != nil {
		_ = r.connection.Close()
	}
}
