package reconnect

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSplitCommandIgualAoRust(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"echo ola", []string{"echo", "ola"}},
		{`"a b" c`, []string{"a b", "c"}},
		{"'x y' z", []string{"x y", "z"}},
		{"  um   dois  ", []string{"um", "dois"}},
	}
	for _, tc := range cases {
		got := SplitCommand(tc.in)
		if len(got) != len(tc.want) {
			t.Fatalf("%q: %#v", tc.in, got)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%q: %#v", tc.in, got)
			}
		}
	}
}

func TestAttemptPulaQuandoNaoHaComando(t *testing.T) {
	ran := false
	ok, err := Attempt(context.Background(), Config{Method: "none", Command: "echo x"}, runtimeThat(&ran))
	if err != nil || ok || ran {
		t.Fatalf("ok=%v err=%v ran=%v", ok, err, ran)
	}
	ok, err = Attempt(context.Background(), Config{Method: "curl_command", Command: "  "}, runtimeThat(&ran))
	if err != nil || ok || ran {
		t.Fatalf("comando vazio ok=%v err=%v ran=%v", ok, err, ran)
	}
}

func TestAttemptFalhaSeOComandoFalha(t *testing.T) {
	runtime := fakeRuntime(true)
	runtime.Run = func(context.Context, string, []string) error { return errors.New("saiu 1") }
	ok, err := Attempt(context.Background(), Config{Method: "router_script", Command: "reboot"}, runtime)
	if err != nil || ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestAttemptSucessoQuandoAInternetVolta(t *testing.T) {
	runtime := fakeRuntime(false)
	calls := 0
	runtime.InternetUp = func(context.Context) bool {
		calls++
		return calls > 2
	}
	ok, err := Attempt(context.Background(), Config{
		Method:   "curl_command",
		Command:  "curl http://{router_ip}/reconnect",
		RouterIP: "192.168.0.1",
	}, runtime)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v calls=%d", ok, err, calls)
	}
}

func TestAttemptDesisteSeAInternetNaoVolta(t *testing.T) {
	runtime := fakeRuntime(false)
	ok, err := Attempt(context.Background(), Config{Method: "curl_command", Command: "true"}, runtime)
	if err != nil || ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func runtimeThat(ran *bool) Runtime {
	runtime := fakeRuntime(true)
	runtime.Run = func(context.Context, string, []string) error {
		*ran = true
		return nil
	}
	return runtime
}

func fakeRuntime(up bool) Runtime {
	now := time.Unix(0, 0)
	return Runtime{
		Run:        func(context.Context, string, []string) error { return nil },
		InternetUp: func(context.Context) bool { return up },
		Sleep: func(_ context.Context, d time.Duration) error {
			now = now.Add(d)
			return nil
		},
		Now: func() time.Time { return now },
	}
}
