//go:build !android && !ios

package native_test

import (
	"encoding/json"
	"encoding/xml"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"localink/native/android"
	"localink/native/ios"
)

func TestMobileConfigMatchesMyGoV1Beta13(t *testing.T) {
	moduleInfo, err := exec.Command("go", "list", "-m", "-json", "github.com/egoist/mygo").Output()
	if err != nil {
		t.Fatal(err)
	}
	var module struct{ Dir, Version string }
	if err := json.Unmarshal(moduleInfo, &module); err != nil {
		t.Fatal(err)
	}
	if module.Version != "v1.0.0-beta.13" || module.Dir == "" {
		t.Fatalf("verify mobile schema for the new MyGo version: %+v", module)
	}
	config := filepath.Join(module.Dir, "cmd", "mygo", "config.go")
	plugins := filepath.Join(module.Dir, "cmd", "mygo", "mobile_plugins.go")
	windows := filepath.Join(module.Dir, "cmd", "mygo", "winsign.go")
	// The shared app config now references MyGo's separately defined Updates type.
	updates := filepath.Join(module.Dir, "cmd", "mygo", "updates.go")
	schema := readSchema(t, config, plugins, windows, updates)

	app := readConfig(t, "../mygo.json")
	schema.check(t, ast.NewIdent("Config"), app, "mygo.json")
	bundleID := app["identifier"].(string)
	iosApp := app["ios"].(map[string]any)
	extension := iosApp["extensions"].([]any)[0].(map[string]any)["path"].(string)
	if !strings.HasSuffix(extension, "/LocalinkShare.appex") || !strings.Contains(readText(t, "ios/ShareExtension/LocalinkShare.xcodeproj/project.pbxproj"), bundleID+".share;") {
		t.Fatal("the app extension build path and bundle ID must match the Xcode target")
	}
	for _, platform := range []string{"android", "ios"} {
		path := filepath.Join(platform, "mygo-plugin.json")
		plugin := readConfig(t, path)
		if len(plugin) != 1 {
			t.Fatalf("%s must contain only the mobile manifest", path)
		}
		schema.check(t, ast.NewIdent("mobilePlugin"), plugin["mobile"], path+".mobile")
		mobile := plugin["mobile"].(map[string]any)
		platformConfig := mobile[platform].(map[string]any)
		const bridgeName = "mygo.Native("
		if !strings.Contains(readText(t, filepath.Join(platform, "bridge.go")), bridgeName+strconv.Quote(mobile["id"].(string))) {
			t.Fatalf("%s mobile.id does not match the Go bridge", path)
		}
		sourceHasClass := false
		for _, pattern := range platformConfig["sources"].([]any) {
			matches, err := filepath.Glob(filepath.Join(platform, pattern.(string)))
			if err != nil || len(matches) == 0 {
				t.Fatalf("%s missing source %s: %v", path, pattern, err)
			}
			for _, match := range matches {
				sourceHasClass = sourceHasClass || strings.Contains(readText(t, match), "class "+platformConfig["class"].(string))
				if strings.Contains(filepath.ToSlash(match), "/ShareExtension/") {
					t.Fatalf("extension source is part of the app plugin: %s", match)
				}
			}
		}
		if !sourceHasClass {
			t.Fatalf("%s sources do not contain the registered plugin class", path)
		}
		if platform == "android" {
			for _, fragment := range platformConfig["application"].([]any) {
				if err := xml.Unmarshal([]byte(fragment.(string)), new(struct{})); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestDesktopNativeAdaptersAreUnavailable(t *testing.T) {
	if android.New() != nil || ios.New() != nil {
		t.Fatal("a mobile adapter was enabled on desktop")
	}
	if err := android.AcquireMulticast(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := android.ReleaseMulticast(t.Context()); err != nil {
		t.Fatal(err)
	}
}

type jsonSchema map[string]ast.Expr

func readSchema(t *testing.T, paths ...string) jsonSchema {
	t.Helper()
	types := make(jsonSchema)
	for _, path := range paths {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if spec, ok := node.(*ast.TypeSpec); ok {
				types[spec.Name.Name] = spec.Type
			}
			return true
		})
	}
	return types
}

func (schema jsonSchema) check(t *testing.T, spec ast.Expr, value any, location string) {
	t.Helper()
	switch spec := spec.(type) {
	case *ast.Ident:
		if def, ok := schema[spec.Name]; ok {
			schema.check(t, def, value, location)
			return
		}
		switch spec.Name {
		case "string":
			if _, ok := value.(string); ok {
				return
			}
		case "int":
			if num, ok := value.(json.Number); ok {
				if _, err := num.Int64(); err == nil {
					return
				}
			}
		case "bool":
			if _, ok := value.(bool); ok {
				return
			}
		case "any":
			return
		}
	case *ast.StarExpr:
		schema.check(t, spec.X, value, location)
		return
	case *ast.MapType:
		if entries, ok := value.(map[string]any); ok {
			for k, v := range entries {
				schema.check(t, spec.Value, v, location+"."+k)
			}
			return
		}
	case *ast.ArrayType:
		if entries, ok := value.([]any); ok {
			for _, v := range entries {
				schema.check(t, spec.Elt, v, location+"[]")
			}
			return
		}
	case *ast.StructType:
		if entries, ok := value.(map[string]any); ok {
			fields := make(map[string]ast.Expr)
			for _, f := range spec.Fields.List {
				if f.Tag != nil {
					tag, err := strconv.Unquote(f.Tag.Value)
					if err != nil {
						t.Fatal(err)
					}
					name, _, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ",")
					fields[name] = f.Type
				}
			}
			for k, v := range entries {
				field, ok := fields[k]
				if !ok {
					t.Fatalf("%s.%s is not in the MyGo schema", location, k)
				}
				schema.check(t, field, v, location+"."+k)
			}
			return
		}
	}
	t.Fatalf("%s has an incompatible JSON type: %T", location, value)
}

func readConfig(t *testing.T, path string) map[string]any {
	t.Helper()
	var config map[string]any
	raw := readText(t, path)
	if !json.Valid([]byte(raw)) {
		t.Fatalf("%s is not valid JSON", path)
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&config); err != nil {
		t.Fatal(err)
	}
	return config
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
