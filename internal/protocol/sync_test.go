package protocol

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// protocolTypes lists every struct of this package that has JSON fields. TestDesktopTypesMirrorProtocol fails when
// one is missing here, so a new type cannot escape the check by being left out.
var protocolTypes = []any{
	Info{}, ModelInfo{}, AgentInfo{}, Recipient{}, Load{}, CutOff{}, TaskWait{}, ContinueTaskRequest{}, Task{}, Event{}, CreateTaskRequest{}, SendMessageRequest{},
	PermissionDecisionRequest{}, PermissionDecisionResponse{}, ReadDirs{}, SetPermissionModeRequest{}, SetPlanModeRequest{}, SetModelRequest{}, SetEffortRequest{}, AgentInstallState{}, SetTitleRequest{}, ArchiveTaskRequest{}, ArchiveTasksRequest{}, ArchiveTasksResponse{}, SlashCommand{},
	SetPinnedRequest{}, SetSeenRequest{}, FolderOutcome{}, DeleteTaskResponse{}, TaskRemoved{}, ProjectGroup{},
	Project{}, UpdateProjectRequest{}, AgentStartupEnv{}, DeviceAgentEnv{}, TestAgentEnvRequest{}, TestAgentEnvResponse{}, ChatRoot{}, SetChatRootRequest{}, WorktreeRoot{}, SetWorktreeRootRequest{}, NewWorktree{}, WorktreeOptions{}, WorktreeStatus{}, TaskGit{}, TaskRepo{}, NewWorktreeRepo{}, WorktreeRepoOption{}, WorktreeBranches{}, WorktreeBranch{}, RepoGit{}, RepoWorktreeStatus{}, ProjectRepo{}, AddReposRequest{}, RemoveRepoRequest{}, RuleFile{}, ProjectRules{}, SaveRulesRequest{}, SetTaskProviderRequest{}, SetTaskAgentRequest{}, AgentCard{}, AgentSwitch{}, AgentRecord{}, WorkdirRequest{}, FolderList{}, Folder{}, ErrorResponse{}, RegisterDeviceRequest{}, TokenResponse{}, PubkeyResponse{}, Device{},
	QueuedMessage{}, SendMessageResponse{}, EditQueuedRequest{}, StepOutput{}, SideQuestion{}, AskSideQuestionRequest{},
	AttachmentRef{}, PublishImageRequest{}, PublishImageResponse{},
	FileEntry{}, DirListing{}, FileContent{},
	TaskSearchHit{},
	LoginDevice{}, LoginRequest{}, Account{}, LoginResponse{}, AcceptInviteRequest{}, AcceptInviteResponse{}, Share{}, PutShareRequest{},
	Trust{}, DelegationGrant{}, CreateDelegationRequest{}, DelegationTokenRequest{}, DelegationTokenResponse{},
	AccountDevice{}, AccessibleDevice{}, ChangePasswordRequest{}, LoginCodeResponse{}, UserSummary{}, AdminUser{},
	CreateInviteRequest{}, InviteResponse{}, ResetPasswordResponse{}, LocalLoginRequest{}, LocalAccount{}, SwitchAccountResponse{},
	TerminalMessage{}, ServerInfo{}, RelayControl{}, TailnetKeyResponse{}, SetDirectRequest{},
	UpdateStatus{}, UpdateBusy{}, DeviceSettings{}, ProxySetting{}, ProxyTestRequest{}, ProxyTestResult{}, RenameDeviceRequest{}, ProviderKeyPush{}, ServiceInfo{}, DeviceAddress{},
	OpenPortRequest{}, RenameDeviceRequest{}, ProviderKeyPush{}, ServiceInfo{}, DeviceAddress{},
	PortMap{}, PortGrant{}, PortGrants{}, PortPerson{}, PutPortGrantRequest{}, CreatePreviewRequest{}, Preview{}, RenameDeviceRequest{}, ProviderKeyPush{}, ServiceInfo{}, DeviceAddress{},
	ProviderConfig{}, ProviderDeviceRoute{}, ProvidersResponse{}, ProviderDeviceState{}, ProviderView{}, ProvidersView{}, SaveProviderRequest{},
	EnvVarMeta{}, EnvVarsResponse{}, EnvVarHeld{}, EnvVarDevice{}, EnvVarPush{}, SaveEnvVarRequest{}, EnvVarDeviceState{}, EnvVarView{}, EnvVarsView{}, EnvVarRef{}, EnvVarsSole{}, AgentEnvRequest{}, AgentEnvResponse{}, AgentSaveEnvRequest{}, AgentEnvList{},
	Memory{}, MemoryVersion{}, AgentMemoryRequest{}, AgentMemoryResponse{}, MemoryNote{}, MessageFrom{}, AskedFor{}, AskedWords{}, Asker{}, TaskCard{}, AgentHubRequest{}, AgentHubResponse{}, NewBoss{}, NewProject{}, ProjectPlan{}, BossWays{}, WaysChange{}, Category{}, CategoryChange{}, AutoStart{}, CategoryRule{}, BossAt{}, BossRule{}, AvatarRule{}, Avatar{}, OffRule{}, BossReach{}, ReachRule{}, CategorySync{}, ProjectMark{}, MarkSaid{}, ProjectSync{}, ProjectMarkView{}, MuteProjectsRequest{}, AutoClean{}, CleanChange{}, CleanRule{}, CleanMore{}, CleanMoreChange{}, CleanMoreRule{}, CleanItem{}, CleanList{}, CleanRequest{}, CleanPick{}, CleanOutcome{}, CleanResponse{}, CleanJob{}, CleanJobItem{}, CleanJobReply{}, CleanedNote{}, CleanRecord{}, HubCaller{}, HubPlace{}, HubCall{}, HubAnswer{}, BossProject{}, HubReport{}, DeviceTool{}, DeviceTools{}, OwnTool{}, StartBossRequest{}, Todo{}, TodoClash{}, TodoRef{}, TodoHalt{}, TodoList{}, TodoChange{}, TodoText{}, TodoTalk{}, TodoStart{}, TodoAsk{}, KeptStart{}, TodoAnswer{}, TodoWords{}, TodoSettled{}, SettledNote{}, ReadOf{}, TodoQueue{}, TodoMove{}, TodoBegin{}, TodoHandover{}, TodoHanded{}, TodoPlace{}, TodoHand{}, MoveTodoRequest{}, SetQueueRequest{}, BossHands{}, HandTask{}, QueueStop{}, QueueRule{}, LegacyMemory{}, LegacyProject{}, ImportMemoriesRequest{}, ImportMemoriesResponse{},
	SaveMemoryRequest{}, MemoryVersionRequest{}, MemoryMember{}, MemoryLimit{}, MemoryStand{}, MemoryPlaces{}, MemoryPlan{}, MemoryPlanProject{}, MemoryPlanDevice{}, MemoryMark{}, MemorySync{}, MemorySyncReply{}, MemoryDevice{}, MemoryScopeView{}, SetMemoryDevicesRequest{}, JoinMemoryScopeRequest{}, SetMemoryDevicesResponse{},
	AllowedSource{}, ModelLimit{}, ModelChoice{}, ModelLimitRule{}, WorkerModelRule{},
	ModelRef{}, AgentPrefs{}, AgentPrefsResponse{}, SaveAgentPrefsRequest{}, LocalSettings{},
	ProbeProviderRequest{}, ProviderModelsResponse{}, ProviderTestResult{},
	ContextUsage{}, ContextUsageCategory{}, ForkOptions{}, ForkTaskRequest{}, ForkWorktree{}, RewindInfo{}, RewindOptions{}, RewindRequest{},
	ExtensionSource{}, MCPSummary{}, Extension{}, FoundExtension{}, ExtensionsResponse{}, ScanExtensionsResponse{},
	Work{}, WorkStand{}, WorkPlace{}, WorkTask{}, WorkRecord{}, WorkDecided{}, WorkRef{}, PlaceWait{}, PlaceHold{}, WorkList{}, ChangeWorkRequest{}, EndWorkRequest{}, ArchiveWorkRequest{}, ArchiveWorkResponse{}, WorkFate{}, WorkNote{}, WorkAsk{}, WorkAskPlace{},
	ImportExtensionsRequest{}, ImportFromDeviceRequest{}, SetExtensionRequest{}, ExportFile{}, ExtensionExport{},
}

var (
	tsType  = regexp.MustCompile(`(?s)export type (\w+) = \{(.*?)\n\};`)
	tsField = regexp.MustCompile(`(?m)^\s+(\w+)\??:`)
	tsEnum  = regexp.MustCompile(`(?s)export type (\w+) =\s*((?:\|?\s*'[^']*'\s*)+);`)
	tsValue = regexp.MustCompile(`'([^']*)'`)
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

// packageSource is what the Go side declares: every struct with a JSON field, the values of each named
// string type and the values of the untyped string constants.
type packageSource struct {
	jsonStructs []string
	enums       map[string][]string
	strings     []string
}

func parsePackage(t *testing.T) packageSource {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := packageSource{enums: map[string][]string{}}
	stringTypes := map[string]bool{}
	var consts []*ast.ValueSpec
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gd.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if st, ok := s.Type.(*ast.StructType); ok {
						for _, fld := range st.Fields.List {
							if fld.Tag != nil && strings.Contains(fld.Tag.Value, `json:"`) {
								out.jsonStructs = append(out.jsonStructs, s.Name.Name)
								break
							}
						}
					} else if id, ok := s.Type.(*ast.Ident); ok && id.Name == "string" {
						stringTypes[s.Name.Name] = true
					}
				case *ast.ValueSpec:
					if gd.Tok == token.CONST {
						consts = append(consts, s)
					}
				}
			}
		}
	}
	for _, c := range consts {
		if len(c.Values) != 1 {
			continue
		}
		lit, ok := c.Values[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			continue
		}
		v, err := strconv.Unquote(lit.Value)
		if err != nil {
			continue
		}
		if id, ok := c.Type.(*ast.Ident); ok {
			if stringTypes[id.Name] {
				out.enums[id.Name] = append(out.enums[id.Name], v)
			}
			continue
		}
		if c.Type == nil {
			out.strings = append(out.strings, v)
		}
	}
	slices.Sort(out.jsonStructs)
	for _, v := range out.enums {
		slices.Sort(v)
	}
	return out
}

// parseTS returns the fields of each struct type and the values of each string union in types.ts.
func parseTS(src string) (structs, enums map[string][]string) {
	structs, enums = map[string][]string{}, map[string][]string{}
	for _, m := range tsType.FindAllStringSubmatch(src, -1) {
		var fields []string
		for _, f := range tsField.FindAllStringSubmatch(m[2], -1) {
			fields = append(fields, f[1])
		}
		slices.Sort(fields)
		structs[m[1]] = fields
	}
	for _, m := range tsEnum.FindAllStringSubmatch(src, -1) {
		var values []string
		for _, v := range tsValue.FindAllStringSubmatch(m[2], -1) {
			values = append(values, v[1])
		}
		slices.Sort(values)
		enums[m[1]] = values
	}
	return structs, enums
}

func readTypesTS(t *testing.T) (structs, enums map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("../../shared/types.ts")
	if err != nil {
		t.Fatal(err)
	}
	structs, enums = parseTS(string(raw))
	return structs, enums
}

func TestDesktopTypesMirrorProtocol(t *testing.T) {
	tsStructs, _ := readTypesTS(t)
	goSrc := parsePackage(t)

	types := map[string]reflect.Type{}
	for _, v := range protocolTypes {
		types[reflect.TypeOf(v).Name()] = reflect.TypeOf(v)
	}
	for name := range types {
		if !slices.Contains(goSrc.jsonStructs, name) {
			t.Errorf("protocolTypes lists %s, which is not a struct with JSON fields in this package", name)
		}
	}
	for _, name := range goSrc.jsonStructs {
		rt, ok := types[name]
		if !ok {
			t.Errorf("%s is not in protocolTypes, so its mirror in shared/types.ts is never checked", name)
			continue
		}
		got, ok := tsStructs[name]
		if !ok {
			t.Errorf("shared/types.ts has no `export type %s`", name)
			continue
		}
		if want := jsonFields(rt); !slices.Equal(got, want) {
			t.Errorf("%s: types.ts fields %v, Go json fields %v", name, got, want)
		}
	}
	for name := range tsStructs {
		if !slices.Contains(goSrc.jsonStructs, name) {
			t.Errorf("shared/types.ts has %s, which internal/protocol does not define", name)
		}
	}
}

// The values a client may see or send are the values riftd and rift-server know.
func TestDesktopEnumsMirrorProtocol(t *testing.T) {
	_, tsEnums := readTypesTS(t)
	goSrc := parsePackage(t)
	for name, values := range goSrc.enums {
		got, ok := tsEnums[name]
		if !ok {
			t.Errorf("shared/types.ts has no `export type %s`", name)
			continue
		}
		if !slices.Equal(got, values) {
			t.Errorf("%s: types.ts has %v, Go has %v", name, got, values)
		}
	}
	for name, values := range tsEnums {
		if _, ok := goSrc.enums[name]; ok {
			continue
		}
		// A union without a Go type of its own, such as the device kinds, still has to match what Go sends.
		for _, v := range values {
			if !slices.Contains(goSrc.strings, v) {
				t.Errorf("shared/types.ts %s has %q, which is not a string constant in internal/protocol", name, v)
			}
		}
	}
}

func TestParseTS(t *testing.T) {
	structs, enums := parseTS("export type A = {\n  x: string;\n  y_z?: number | null;\n};\n\nexport type B = {\n  k: 'a' | 'b';\n};\n" +
		"export type C = 'one' | 'two';\nexport type D =\n  | 'x'\n  | 'y';\nexport type E = Record<string, string>;\n")
	wantStructs := map[string][]string{"A": {"x", "y_z"}, "B": {"k"}}
	if !reflect.DeepEqual(structs, wantStructs) {
		t.Fatalf("structs: got %v, want %v", structs, wantStructs)
	}
	wantEnums := map[string][]string{"C": {"one", "two"}, "D": {"x", "y"}}

	if !reflect.DeepEqual(enums, wantEnums) {
		t.Fatalf("enums: got %v, want %v", enums, wantEnums)
	}
}
