package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/clientstate"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func enableProfileAI(t GinkgoTInterface, s service.Selection) {
	GinkgoHelper()
	ctx := context.Background()
	writer, e := service.OpenWriter(s)
	Expect(e).NotTo(HaveOccurred())
	defer func() { Expect(writer.Close()).To(Succeed()) }()
	Expect(writer.PrepareStorageBootstrap(nil)).To(Succeed())
	store := foundation.New(nil)
	_, closeStore, e := store.Prepare(ctx, writer.Profile)
	Expect(e).NotTo(HaveOccurred())
	defer func() { Expect(closeStore()).To(Succeed()) }()
	Expect(writer.MarkStorageReady(nil)).To(Succeed())
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var value map[string]any
		if e = json.Unmarshal(cfg.Value, &value); e != nil {
			return e
		}
		value["ai"] = map[string]any{"enabled": true}
		cfg.Value, e = json.Marshal(value)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
}

var _ = It("GCLI03 actual production executable keeps binary SHA refusal before native execution and retains its paused original implicit request", Label("integration"), func() {
	t := GinkgoT()
	selection := selection(t)
	initProfile(t, selection)
	enableProfileAI(t, selection)
	peer := filepath.Join(t.TempDir(), "unsupported-peer")
	Expect(os.WriteFile(peer, []byte("#!/bin/sh\nexit 9\n"), 0700)).To(Succeed())
	daemon := startDaemon(t, selection, availablePort(t), "--provider-binary", peer)
	owner, token := bootstrapOwnerCLI(t, selection, daemon.id.Endpoint, "unsupported peer owner")
	root, flags := callerProfile(t, selection, owner, token, daemon.id.Endpoint)
	flags = append(flags, "--data-dir", selection.DataDir)
	api, e := client.New(daemon.id.Endpoint, selection.Profile, client.Credential{Endpoint: daemon.id.Endpoint, Profile: selection.Profile, LibraryID: owner.LibraryID, Token: token})
	Expect(e).NotTo(HaveOccurred())
	identity, e := api.Identity(context.Background())
	Expect(e).NotTo(HaveOccurred())
	input := filepath.Join(t.TempDir(), "request.json")
	generationCLIInput(input, identity.UnfiledProjectID)
	raw := cli(t, 5, append([]string{"generate", "--request-file", input}, flags...)...)
	var response struct {
		Data struct {
			Operation string     `json:"operation_id"`
			Job       domain.Job `json:"job_outcome"`
		}
	}
	Expect(json.NewDecoder(bytes.NewReader(raw)).Decode(&response)).To(Succeed())
	Expect(response.Data.Job.State).To(Equal("paused"))
	Expect(response.Data.Job.Error).To(Equal("unsupported_version"))
	Expect(response.Data.Job.ProviderAttempts.Unknown).To(BeZero())
	Expect(response.Data.Job.ProviderAttempts.LatestState).To(Equal("prepared"))
	state, e := clientstate.New(root)
	Expect(e).NotTo(HaveOccurred())
	candidate, _ := service.NewID()
	same, e := state.UseCommandPending(context.Background(), identity, clientstate.CommandIntent{Method: "POST", Target: "/api/v1/generations", SourcePath: input}, candidate)
	Expect(e).NotTo(HaveOccurred())
	Expect(same).To(Equal(response.Data.Operation))
	Expect(os.Remove(input)).To(Succeed())
	again := cli(t, 5, append([]string{"generate", "--request-file", input}, flags...)...)
	var replayed struct {
		Data struct {
			Operation string     `json:"operation_id"`
			Job       domain.Job `json:"job_outcome"`
		}
	}
	Expect(json.NewDecoder(bytes.NewReader(again)).Decode(&replayed)).To(Succeed())
	Expect(replayed.Data.Operation).To(Equal(response.Data.Operation))
	Expect(replayed.Data.Job.ID).To(Equal(response.Data.Job.ID))
	Expect(replayed.Data.Job.ProviderAttempts.Count).To(Equal(1))
	cli(t, 0, append([]string{"service", "stop"}, profileArgs(selection)...)...)
	daemon.wait(t)
})
