package main

import (
	"context"
	"fmt"
	"log"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
)

func main() {
	appID := 619315                               // your api_id
	appHash := "c86808b900c11f875595f263a1446126" // your api_hash
	phone := "+917970922297"

	client := telegram.NewClient(appID, appHash, telegram.Options{
		SessionStorage: &telegram.FileSessionStorage{Path: "session.json"},
	})

	if err := client.Run(context.Background(), func(ctx context.Context) error {
		flow := auth.NewFlow(
			auth.Constant(
				phone,
				"Suckmya$$286",
				auth.CodeAuthenticatorFunc(func(ctx context.Context, sentCode *tg.AuthSentCode) (string, error) {
					fmt.Print("Enter the code: ")
					var code string
					_, err := fmt.Scanln(&code)
					return code, err
				}),
			),
			auth.SendCodeOptions{},
		)

		return client.Auth().IfNecessary(ctx, flow)
	}); err != nil {
		log.Fatal(err)
	}

	log.Println("✅ Session file created: session.json")
}
