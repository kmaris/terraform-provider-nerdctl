package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestSplitLines(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"empty", "", nil},
		{"whitespace only", "  \n\t\n", nil},
		{"trailing newline", "a\nb\n", []string{"a", "b"}},
		{"blank lines between", "a\n\n b \nc", []string{"a", "b", "c"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := splitLines(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("splitLines(%q) = %#v, want %#v", c.in, got, c.want)
			}
		})
	}
}

func TestFilterArgs(t *testing.T) {
	ctx := context.Background()
	filterType := types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":   types.StringType,
		"values": types.ListType{ElemType: types.StringType},
	}}

	// Null set → no args, no diagnostics.
	nullSet := types.SetNull(filterType)
	if args, diags := filterArgs(ctx, nullSet); diags.HasError() || args != nil {
		t.Fatalf("filterArgs(null) = %#v, %v; want nil, no error", args, diags)
	}

	// Two blocks, one with two values → one --filter per value, ANDed.
	mkBlock := func(name string, vals ...string) attr.Value {
		valList, d := types.ListValueFrom(ctx, types.StringType, vals)
		if d.HasError() {
			t.Fatalf("building values list: %v", d)
		}
		obj, d := types.ObjectValue(filterType.AttrTypes, map[string]attr.Value{
			"name":   types.StringValue(name),
			"values": valList,
		})
		if d.HasError() {
			t.Fatalf("building filter object: %v", d)
		}
		return obj
	}
	set, d := types.SetValue(filterType, []attr.Value{
		mkBlock("label", "type=fish", "species=salmon"),
		mkBlock("name", "tank-"),
	})
	if d.HasError() {
		t.Fatalf("building set: %v", d)
	}

	args, diags := filterArgs(ctx, set)
	if diags.HasError() {
		t.Fatalf("filterArgs returned diagnostics: %v", diags)
	}
	// Set ordering is not deterministic, so assert on membership in pairs.
	pairs := map[string]bool{}
	for i := 0; i+1 < len(args); i += 2 {
		if args[i] != "--filter" {
			t.Fatalf("expected --filter at %d, got %q (args=%#v)", i, args[i], args)
		}
		pairs[args[i+1]] = true
	}
	want := []string{"label=type=fish", "label=species=salmon", "name=tank-"}
	if len(pairs) != len(want) {
		t.Fatalf("got %d filter values, want %d (args=%#v)", len(pairs), len(want), args)
	}
	for _, w := range want {
		if !pairs[w] {
			t.Errorf("missing filter value %q in %#v", w, args)
		}
	}
}

func TestParseVolumeInspects(t *testing.T) {
	out := `[
	  {"Name":"a","Mountpoint":"/var/lib/a","Labels":{"env":"prod","nerdctl/x":"y"}},
	  {"Name":"b","Mountpoint":"/var/lib/b","Labels":null}
	]`
	infos, err := parseVolumeInspects(out)
	if err != nil {
		t.Fatalf("parseVolumeInspects: %v", err)
	}
	if len(infos) != 2 {
		t.Fatalf("got %d volumes, want 2", len(infos))
	}
	if infos[0].Name != "a" || infos[0].Mountpoint != "/var/lib/a" {
		t.Errorf("volume 0 = %+v", infos[0])
	}
	if infos[1].Name != "b" {
		t.Errorf("volume 1 name = %q, want b", infos[1].Name)
	}
}

func TestParseImageInspects(t *testing.T) {
	out := `[
	  {"Id":"sha256:aaa","RepoTags":["alpine:3","alpine:latest"],"RepoDigests":["alpine@sha256:ddd"]},
	  {"Id":"sha256:bbb","RepoTags":["<none>:<none>"],"RepoDigests":["<none>@<none>"]}
	]`
	items, err := parseImageInspects(out)
	if err != nil {
		t.Fatalf("parseImageInspects: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d images, want 2", len(items))
	}
	if got := items[0].RepoTags; !reflect.DeepEqual(got, []string{"alpine:3", "alpine:latest"}) {
		t.Errorf("image 0 repo tags = %#v", got)
	}
	if items[0].RepoDigest != "alpine@sha256:ddd" {
		t.Errorf("image 0 repo digest = %q", items[0].RepoDigest)
	}
	// The untagged image drops its <none> placeholders.
	if got := items[1].RepoTags; !reflect.DeepEqual(got, []string{}) {
		t.Errorf("image 1 repo tags = %#v, want empty", got)
	}
	if items[1].RepoDigest != "" {
		t.Errorf("image 1 repo digest = %q, want empty", items[1].RepoDigest)
	}
}

func TestParseContainerInspectsName(t *testing.T) {
	out := `[
	  {"Id":"c1","Name":"/web","State":{"Status":"running","Running":true}},
	  {"Id":"c2","Name":"db","State":{"Status":"exited","Running":false}}
	]`
	infos, err := parseContainerInspects(out)
	if err != nil {
		t.Fatalf("parseContainerInspects: %v", err)
	}
	if len(infos) != 2 {
		t.Fatalf("got %d containers, want 2", len(infos))
	}
	// name() strips the leading slash the dockercompat output may carry.
	if got := infos[0].name(); got != "web" {
		t.Errorf("container 0 name = %q, want web", got)
	}
	if got := infos[1].name(); got != "db" {
		t.Errorf("container 1 name = %q, want db", got)
	}
}
