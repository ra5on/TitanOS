package docker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// 1.52: the speech apps are found by the labels of their containers – only
// for apps TitanOS keeps –, Phonon also by its image without labels; the
// token of Phonon is read as "has one", never kept.
func TestSpeechAppsAreFoundByLabelsAndImage(t *testing.T) {
	m, _, _ := newTestManager(t)
	for _, app := range []string{"whisper-wyoming", "phonon", "speaches"} {
		if err := m.store.Write(composeFile(app), []byte("services: {}\n")); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			w.Write([]byte(`[
			 {"Id":"w1","Image":"lscr.io/linuxserver/faster-whisper:v3.8.1-ls13@sha256:abc","State":"running",
			  "Labels":{"com.docker.compose.project":"whisper-wyoming","com.docker.compose.service":"whisper","titanos.speech.role":"stt","titanos.speech.engine":"whisper","titanos.speech.wyoming":"10300"}},
			 {"Id":"p1","Image":"ghcr.io/gradium-ai/ptts-openai-server:latest","State":"running","Labels":{"com.docker.compose.project":"phonon","com.docker.compose.service":"phonon"}},
			 {"Id":"pi","Image":"ghcr.io/gradium-ai/ptts-openai-server:latest","State":"exited","Labels":{"com.docker.compose.project":"phonon","com.docker.compose.service":"init"}},
			 {"Id":"s1","Image":"ghcr.io/speaches-ai/speaches:latest-cuda","State":"running","Labels":{"com.docker.compose.project":"speaches"}},
			 {"Id":"x1","Image":"lscr.io/linuxserver/piper:latest","State":"running","Labels":{"com.docker.compose.project":"foreign","titanos.speech.role":"tts","titanos.speech.engine":"piper","titanos.speech.wyoming":"10200"}},
			 {"Id":"b1","Image":"x","State":"running","Labels":{"com.docker.compose.project":"whisper-wyoming","titanos.speech.role":"stt","titanos.speech.engine":"speaches","titanos.speech.wyoming":"1"}}]`))
		case strings.HasSuffix(r.URL.Path, "/containers/w1/json"):
			w.Write([]byte(`{"Id":"w1","Image":"sha256:cpu","State":{"Running":true,"Status":"running"},
			 "Config":{"Image":"lscr.io/linuxserver/faster-whisper:v3.8.1-ls13@sha256:abc","Env":["WHISPER_MODEL=/config/tiny"]},
			 "HostConfig":{"NetworkMode":"titanos-speech","PortBindings":{}},
			 "Mounts":[{"Source":"/mnt/Data/.titanos/speech/whisper","Destination":"/config"}],
			 "NetworkSettings":{"Networks":{"titanos-speech":{"IPAddress":"172.30.0.5"}}}}`))
		case strings.HasSuffix(r.URL.Path, "/containers/pi/json"):
			// The service that prepares Phonon's folder: the same image, no Wyoming.
			w.Write([]byte(`{"Id":"pi","Image":"sha256:ph","State":{"Running":false,"Status":"exited"},"Config":{"Image":"ghcr.io/gradium-ai/ptts-openai-server:latest","Env":["PATH=/bin"]}}`))
		case strings.HasSuffix(r.URL.Path, "/containers/p1/json"):
			w.Write([]byte(`{"Id":"p1","Image":"sha256:ph","State":{"Running":true,"Status":"running"},
			 "Config":{"Image":"ghcr.io/gradium-ai/ptts-openai-server:latest","Env":["HF_TOKEN=hf_secret_value","PHONON_LANG=de","PTTS_WYOMING_ADDR=0.0.0.0:10200"]},
			 "HostConfig":{"PortBindings":{"10200/tcp":[{"HostPort":"10220"}]}},
			 "NetworkSettings":{"Networks":{"phonon_default":{"IPAddress":"172.18.0.3"}}}}`))
		default:
			t.Errorf("asked %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	m.api.http = &http.Client{Transport: lanTransport{base: http.DefaultTransport, target: target}}
	list, err := m.SpeechApps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("found %+v", list)
	}
	w, p := list[0], list[1]
	if w.App != "whisper-wyoming" || w.Role != "stt" || w.Engine != "whisper" || w.Wyoming != 10300 || w.Networks["titanos-speech"] != "172.30.0.5" || w.Published || len(w.Mounts) != 1 || w.Token {
		t.Errorf("whisper: %+v", w)
	}
	if p.App != "phonon" || p.Role != "tts" || p.Engine != "phonon" || p.Wyoming != 10200 || !p.Published || !p.Token {
		t.Errorf("phonon: %+v", p)
	}
	if strings.Contains(strings.ToLower(strings.Join([]string{w.Image, p.Image, p.State}, " ")), "hf_secret") {
		t.Error("the token was kept")
	}
}

func TestUsesSpeechNetwork(t *testing.T) {
	for text, want := range map[string]bool{
		"services:\n  a:\n    networks: [titanos-speech]\nnetworks:\n  titanos-speech:\n    external: true\n": true,
		"networks:\n  speech:\n    name: titanos-speech\n    external: true\n":                                true,
		"services:\n  a:\n    image: x # titanos-speech\n":                                                    false,
		"services:\n  a:\n    image: x\n":                                                                     false,
	} {
		if got := usesSpeechNetwork(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

// Another app with Phonon's image was updated: Docker lists this container
// with the bare image ID only.
func TestPhononIsFoundWhenItsTagMovedOn(t *testing.T) {
	m, _, _ := newTestManager(t)
	if err := m.store.Write(composeFile("phonon"), []byte("services: {}\n")); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			w.Write([]byte(`[
			 {"Id":"p1","Image":"sha256:old","ImageID":"sha256:old","State":"running","Labels":{"com.docker.compose.project":"phonon","com.docker.compose.service":"phonon"}},
			 {"Id":"gone","Image":"sha256:old","ImageID":"sha256:old","State":"running","Labels":{"com.docker.compose.project":"phonon"}},
			 {"Id":"x1","Image":"sha256:old","ImageID":"sha256:old","State":"running","Labels":{"com.docker.compose.project":"foreign"}}]`))
		case strings.HasSuffix(r.URL.Path, "/containers/p1/json"):
			w.Write([]byte(`{"Id":"p1","Image":"sha256:old","State":{"Running":true,"Status":"running"},
			 "Config":{"Image":"ghcr.io/gradium-ai/ptts-openai-server:latest","Env":["PTTS_WYOMING_ADDR=0.0.0.0:10200"]}}`))
		case strings.HasSuffix(r.URL.Path, "/containers/gone/json"):
			http.Error(w, `{"message":"no such container"}`, http.StatusNotFound)
		default:
			t.Errorf("asked %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	m.api = &client{http: &http.Client{Transport: rewriteTransport{server.URL}}}
	list, err := m.SpeechApps(context.Background())
	if err != nil || len(list) != 1 || list[0].Container != "p1" || list[0].Engine != "phonon" {
		t.Fatalf("found %+v, %v", list, err)
	}
}
