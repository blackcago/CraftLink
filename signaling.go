package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type signaling interface {
	send(context.Context, signal) error
	wait(context.Context, func(signal) bool) (signal, error)
}

var brokers = []string{"wss://broker.emqx.io:8084/mqtt", "wss://broker.hivemq.com:8884/mqtt"}

// The two brokers carry the same authenticated ciphertext. Retained messages
// are neither published nor accepted. Each worker keeps only the current step.
type liveRoom struct {
	box      mailbox
	incoming chan signal
	queues   []chan string
	ready    chan struct{}
	cancel   context.CancelFunc
}

func openRoom(ctx context.Context, secret string, servers []string) (*liveRoom, error) {
	ctx, cancel := context.WithCancel(ctx)
	r := &liveRoom{box: mail(secret), incoming: make(chan signal, 32), ready: make(chan struct{}, 1), cancel: cancel}
	hash := sha256.Sum256([]byte("CraftLink/live/v1/" + secret))
	topic := fmt.Sprintf("craftlink/v1/%x", hash[:20])
	for _, server := range servers {
		q := make(chan string, 1)
		r.queues = append(r.queues, q)
		go r.worker(ctx, server, topic, q)
	}
	select {
	case <-r.ready:
		return r, nil
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	case <-time.After(23 * time.Second):
		cancel()
		return nil, errChannels
	}
}

var errChannels = errors.New("Оба канала приглашений недоступны. Попробуйте на обоих ПК режим ntfy.sh или ручной обмен.")

func await(ctx context.Context, t mqtt.Token) bool {
	select {
	case <-ctx.Done():
		return false
	case <-t.Done():
		return t.Error() == nil
	case <-time.After(10 * time.Second):
		return false
	}
}
func (r *liveRoom) worker(ctx context.Context, server, topic string, q chan string) {
	var last string
	for ctx.Err() == nil {
		lost := make(chan struct{}, 1)
		opts := mqtt.NewClientOptions().AddBroker(server).SetClientID(token(12)).SetCleanSession(true).SetAutoReconnect(false).SetConnectTimeout(8 * time.Second).SetWriteTimeout(5 * time.Second).SetKeepAlive(20 * time.Second).SetPingTimeout(6 * time.Second)
		opts.SetConnectionLostHandler(func(mqtt.Client, error) {
			select {
			case lost <- struct{}{}:
			default:
			}
		})
		c := mqtt.NewClient(opts)
		receive := func(_ mqtt.Client, msg mqtt.Message) {
			if msg.Retained() || msg.Topic() != topic || len(msg.Payload()) > 32768 {
				return
			}
			if v, ok := r.box.unpack(string(msg.Payload())); ok {
				select {
				case r.incoming <- v:
				default:
				}
			}
		}
		if await(ctx, c.Connect()) && await(ctx, c.Subscribe(topic, 1, receive)) {
			select {
			case r.ready <- struct{}{}:
			default:
			}
			tick := time.NewTicker(6 * time.Second)
			select {
			case last = <-q:
			default:
			}
			for ctx.Err() == nil {
				if last != "" && !await(ctx, c.Publish(topic, 1, false, last)) {
					break
				}
				select {
				case <-ctx.Done():
				case <-lost:
					tick.Stop()
					c.Disconnect(0)
					goto retry
				case last = <-q:
				case <-tick.C:
				}
			}
			tick.Stop()
		}
		c.Disconnect(100)
	retry:
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
func (r *liveRoom) send(ctx context.Context, v signal) error {
	body := r.box.pack(v)
	for _, q := range r.queues {
		select {
		case <-q:
		default:
		}
		select {
		case q <- body:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if v.Kind == "no" {
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
		}
	}
	return nil
}
func (r *liveRoom) wait(ctx context.Context, match func(signal) bool) (signal, error) {
	for {
		select {
		case <-ctx.Done():
			return signal{}, ctx.Err()
		case v := <-r.incoming:
			if match(v) {
				return v, nil
			}
		}
	}
}
