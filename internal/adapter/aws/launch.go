package aws

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	poddomain "hop.top/pod/internal/domain"
)

// Override keys read by the adapter (spec `overrides:`).
const (
	keyLaunchTemplate = "aws.launch_template"
	keyTemplateVer    = "aws.launch_template_version"
	keyInstanceType   = "aws.instance_type"
	keyImageID        = "aws.image_id"
	keyKeyName        = "aws.key_name"
	keySubnet         = "aws.subnet_id"
	keySecurityGroups = "aws.security_group_ids"
	keyInstanceProf   = "aws.instance_profile"
	keyNoPublicIP     = "aws.no_public_ip"
	keyTags           = "aws.tags"
	keyRegion         = "aws.region"
	keyConnectAddr    = "aws.connect_address"
)

// Connect-address modes.
const (
	addrPublic  = "public"
	addrPrivate = "private"
)

// podTagPrefix marks tags pod owns; user tags may not use it.
const podTagPrefix = "pod:"

var (
	templateIDRe   = regexp.MustCompile(`^lt-[0-9a-f]+$`)
	templateNameRe = regexp.MustCompile(`^[A-Za-z0-9()./_-]{3,128}$`)
	templateVerRe  = regexp.MustCompile(`^(\$Default|\$Latest|[0-9]+)$`)
	subnetRe       = regexp.MustCompile(`^subnet-[0-9a-f]+$`)
	sgRe           = regexp.MustCompile(`^sg-[0-9a-f]+$`)
)

// launchConfig is the validated, typed form of the aws.* overrides
// that shape `aws ec2 run-instances`. Empty fields mean "not set":
// with a launch template they are left to the template.
type launchConfig struct {
	template     string // raw name or lt-id
	templateVer  string
	instanceType string
	imageID      string
	keyName      string
	subnetID     string
	secGroups    []string
	profile      string
	noPublicIP   bool
	tags         map[string]string // user tags only
	region       string
}

// parseLaunchConfig reads and validates the overrides. spec.Image,
// when set, counts as an explicit image id.
func parseLaunchConfig(spec poddomain.PodSpec) (*launchConfig, error) {
	ov := spec.Overrides
	c := &launchConfig{}
	var err error
	str := func(key string) string {
		if err != nil {
			return ""
		}
		v, ok := ov[key]
		if !ok || v == nil {
			return ""
		}
		s, isStr := v.(string)
		if !isStr {
			err = fmt.Errorf("%s must be a string, got %T", key, v)
			return ""
		}
		return strings.TrimSpace(s)
	}
	c.template = str(keyLaunchTemplate)
	c.templateVer = str(keyTemplateVer)
	c.instanceType = str(keyInstanceType)
	c.imageID = str(keyImageID)
	c.keyName = str(keyKeyName)
	c.subnetID = str(keySubnet)
	c.profile = str(keyInstanceProf)
	c.region = str(keyRegion)
	mode := str(keyConnectAddr)
	if err != nil {
		return nil, err
	}
	if c.imageID == "" {
		c.imageID = spec.Image
	}

	if c.template != "" && !templateIDRe.MatchString(c.template) &&
		!templateNameRe.MatchString(c.template) {
		return nil, fmt.Errorf("invalid launch template %q: want a name or an lt-… id", c.template)
	}
	if c.templateVer != "" {
		if c.template == "" {
			return nil, fmt.Errorf("%s requires %s", keyTemplateVer, keyLaunchTemplate)
		}
		if !templateVerRe.MatchString(c.templateVer) {
			return nil, fmt.Errorf("%s %q: want $Default, $Latest or a version number", keyTemplateVer, c.templateVer)
		}
	}
	if c.subnetID != "" && !subnetRe.MatchString(c.subnetID) {
		return nil, fmt.Errorf("%s %q: want subnet-…", keySubnet, c.subnetID)
	}
	if c.secGroups, err = stringList(ov[keySecurityGroups], keySecurityGroups); err != nil {
		return nil, err
	}
	for _, g := range c.secGroups {
		if !sgRe.MatchString(g) {
			return nil, fmt.Errorf("%s %q: want sg-…", keySecurityGroups, g)
		}
	}
	if v, ok := ov[keyNoPublicIP]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return nil, fmt.Errorf("%s must be a bool, got %T", keyNoPublicIP, v)
		}
		c.noPublicIP = b
	}
	if c.tags, err = parseTags(ov[keyTags]); err != nil {
		return nil, err
	}
	if mode != "" && mode != addrPublic && mode != addrPrivate {
		return nil, fmt.Errorf("%s %q: want %s or %s", keyConnectAddr, mode, addrPublic, addrPrivate)
	}
	return c, nil
}

// stringList accepts a YAML list or a comma-separated string.
func stringList(v any, key string) ([]string, error) {
	var raw []string
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string:
		raw = strings.Split(x, ",")
	case []string:
		raw = x
	case []any:
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, fmt.Errorf("%s: entries must be strings, got %T", key, e)
			}
			raw = append(raw, s)
		}
	default:
		return nil, fmt.Errorf("%s must be a list or comma-separated string, got %T", key, v)
	}
	var out []string
	for _, s := range raw {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

// parseTags accepts a map or a list of key=value strings.
func parseTags(v any) (map[string]string, error) {
	out := map[string]string{}
	add := func(k, val string) error {
		if k == "" {
			return fmt.Errorf("%s: empty tag key", keyTags)
		}
		if strings.HasPrefix(k, podTagPrefix) {
			return fmt.Errorf("%s: tag key %q is reserved for pod (prefix %q)", keyTags, k, podTagPrefix)
		}
		out[k] = val
		return nil
	}
	switch x := v.(type) {
	case nil:
		return nil, nil
	case map[string]string:
		for k, val := range x {
			if err := add(k, val); err != nil {
				return nil, err
			}
		}
	case map[string]any:
		for k, val := range x {
			s, ok := val.(string)
			if !ok {
				return nil, fmt.Errorf("%s: value of %q must be a string, got %T", keyTags, k, val)
			}
			if err := add(k, s); err != nil {
				return nil, err
			}
		}
	default:
		list, err := stringList(v, keyTags)
		if err != nil {
			return nil, err
		}
		for _, kv := range list {
			k, val, ok := strings.Cut(kv, "=")
			if !ok {
				return nil, fmt.Errorf("%s: entry %q is not key=value", keyTags, kv)
			}
			if err := add(strings.TrimSpace(k), val); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// runInstancesArgs builds the argv for `aws ec2 run-instances`.
// Defaults (instance type from CPU/RAM, placeholder image) apply only
// when no launch template is set; with a template, only explicitly
// set options are passed so the template's values stand.
func (c *launchConfig) runInstancesArgs(spec poddomain.PodSpec) []string {
	args := []string{"ec2", "run-instances"}
	imageID, instanceType := c.imageID, c.instanceType
	if c.template == "" {
		if instanceType == "" {
			instanceType = defaultInstanceType(spec)
		}
		if imageID == "" {
			// Placeholder; an image is required without a template.
			imageID = "ami-xxxxxxxx"
		}
	} else {
		args = append(args, "--launch-template", c.templateArg())
	}
	if imageID != "" {
		args = append(args, "--image-id", imageID)
	}
	if instanceType != "" {
		args = append(args, "--instance-type", instanceType)
	}
	if c.subnetID != "" {
		args = append(args, "--subnet-id", c.subnetID)
	}
	if len(c.secGroups) > 0 {
		args = append(args, "--security-group-ids")
		args = append(args, c.secGroups...)
	}
	if c.profile != "" {
		args = append(args, "--iam-instance-profile", profileArg(c.profile))
	}
	if c.keyName != "" {
		args = append(args, "--key-name", c.keyName)
	}
	if c.noPublicIP {
		// The CLI folds this with --subnet-id/--security-group-ids
		// into network interface 0 (verified with aws-cli 2.43).
		args = append(args, "--no-associate-public-ip-address")
	}
	args = append(args, "--count", "1", "--output", "json",
		"--tag-specifications", c.tagSpecs(spec.Name))
	if c.region != "" {
		args = append(args, "--region", c.region)
	}
	return args
}

func (c *launchConfig) templateArg() string {
	field := "LaunchTemplateName="
	if templateIDRe.MatchString(c.template) {
		field = "LaunchTemplateId="
	}
	s := field + c.template
	if c.templateVer != "" {
		s += ",Version=" + c.templateVer
	}
	return s
}

func profileArg(p string) string {
	if strings.HasPrefix(p, "arn:") {
		return "Arn=" + p
	}
	return "Name=" + p
}

func defaultInstanceType(spec poddomain.PodSpec) string {
	switch {
	case spec.CPU == 1 && spec.RAM <= 1:
		return "t2.micro"
	case spec.CPU == 1 && spec.RAM <= 2:
		return "t2.small"
	case spec.CPU == 2 && spec.RAM <= 4:
		return "t2.medium"
	}
	return "t2.micro"
}

type awsTag struct{ Key, Value string }

// tagSpecs renders the --tag-specifications JSON: the same tags on
// the instance and its volumes. Pod's own tags are always present
// (user keys under the reserved prefix are rejected at parse time).
func (c *launchConfig) tagSpecs(name string) string {
	merged := map[string]string{}
	for k, v := range c.tags {
		merged[k] = v
	}
	merged[podTagPrefix+"managed"] = "true"
	if name != "" {
		merged[podTagPrefix+"name"] = name
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tags := make([]awsTag, 0, len(keys))
	for _, k := range keys {
		tags = append(tags, awsTag{k, merged[k]})
	}
	type spec struct {
		ResourceType string
		Tags         []awsTag
	}
	b, _ := json.Marshal([]spec{
		{"instance", tags}, {"volume", tags},
	})
	return string(b)
}
