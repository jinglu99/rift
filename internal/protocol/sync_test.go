package protocol

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var protocolTypes = []any{
	Info{}, ModelInfo{}, AgentInfo{}, Load{}, Task{}, Event{}, CreateTaskRequest{}, SendMessageRequest{},
	PermissionDecisionRequest{}, PermissionDecisionResponse{}, SetPermissionModeRequest{}, SetPlanModeRequest{}, SetModelRequest{}, SetTitleRequest{}, ArchiveTasksRequest{}, ArchiveTasksResponse{}, SlashCommand{},
	Project{}, UpdateProjectRequest{}, WorkdirRequest{}, ErrorResponse{}, RegisterDeviceRequest{}, TokenResponse{}, PubkeyResponse{}, Device{},
	QueuedMessage{}, SendMessageResponse{}, EditQueuedRequest{}, StepOutput{}, SideQuestion{}, AskSideQuestionRequest{},
	AttachmentRef{}, PublishImageRequest{}, PublishImageResponse{},
	FileEntry{}, DirListing{}, FileContent{},
	TaskSearchHit{},
	LoginDevice{}, LoginRequest{}, Account{}, LoginResponse{}, AcceptInviteRequest{}, AcceptInviteResponse{}, Share{}, PutShareRequest{},
	Trust{}, AccountDevice{}, AccessibleDevice{}, ChangePasswordRequest{}, LoginCodeResponse{}, UserSummary{}, AdminUser{},
	CreateInviteRequest{}, InviteResponse{}, ResetPasswordResponse{}, LocalLoginRequest{}, LocalAccount{}, SwitchAccountResponse{},
	TerminalMessage{}, ServerInfo{}, TailnetKeyResponse{}, SetDirectRequest{},
	ProviderConfig{}, ProviderDeviceRoute{}, ProvidersResponse{}, ProviderDeviceState{}, ProviderView{}, ProvidersView{}, SaveProviderRequest{},
}

var (
	tsType  = regexp.MustCompile(`(?s)export type (\w+) = \{(.*?)\n\};`)
	tsField = regexp.MustCompile(`(?m)^\s+(\w+)\??:`)
)

func jsonFields(t reflect.Type) []string {
	var out []string
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func parseTS(src string) map[string][]string {
	types := map[string][]string{}
	for _, m := range tsType.FindAllStringSubmatch(src, -1) {
		var fields []string
		for _, f := range tsField.FindAllStringSubmatch(m[2], -1) {
			fields = append(fields, f[1])
		}
		slices.Sort(fields)
		types[m[1]] = fields
	}
	return types
}

func TestDesktopTypesMirrorProtocol(t *testing.T) {
	src, err := os.ReadFile("../../shared/types.ts")
	if err != nil {
		t.Fatal(err)
	}
	ts := parseTS(string(src))
	for _, v := range protocolTypes {
		rt := reflect.TypeOf(v)
		got, ok := ts[rt.Name()]
		if !ok {
			t.Errorf("shared/types.ts has no `export type %s`", rt.Name())
			continue
		}
		if want := jsonFields(rt); !slices.Equal(got, want) {
			t.Errorf("%s: types.ts fields %v, Go json fields %v", rt.Name(), got, want)
		}
	}
}

func TestParseTS(t *testing.T) {
	got := parseTS("export type A = {\n  x: string;\n  y_z?: number | null;\n};\n\nexport type B = {\n  k: 'a' | 'b';\n};\n")
	want := map[string][]string{"A": {"x", "y_z"}, "B": {"k"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
