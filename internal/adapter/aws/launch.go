package aws

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	poddomain "hop.top/pod/internal/domain"
)

// AWS-only override keys (spec `overrides:`). Everything provider
// neutral (template, network, firewalls, identity profile, labels,
// public IP, connect) comes from the shared spec `placement:` block.
const (
	keyInstanceType = "aws.instance_type"
	keyImageID      = "aws.image_id"
	keyKeyName      = "aws.key_name"
	keyRegion       = "aws.region"
)

var (
	templateIDRe   = regexp.MustCompile(`^lt-[0-9a-f]+$`)
	templateNameRe = regexp.MustCompile(`^[A-Za-z0-9()./_-]{3,128}$`)
	templateVerRe  = regexp.MustCompile(`^(\$Default|\$Latest|[0-9]+)$`)
	subnetRe       = regexp.MustCompile(`^subnet-[0-9a-f]+$`)
	sgRe           = regexp.MustCompile(`^sg-[0-9a-f]+$`)
)

// launchConfig is the typed form of the placement block plus the
// AWS-only overrides, validated for AWS id formats. Empty fields
// mean "not set": with a launch template they are left to it.
type launchConfig struct {
	template     string // raw name or lt-id
	templateVer  string
	instanceType string
	imageID      string
	keyName      string
	subnetID     string
	secGroups    []string
	profile      string
	publicIP     *bool
	placement    *poddomain.Placement
	region       string
}

// parseLaunchConfig reads the placement and overrides. spec.Image,
// when set, counts as an explicit image id.
func parseLaunchConfig(spec poddomain.PodSpec) (*launchConfig, error) {
	if err := spec.Placement.Validate(); err != nil {
		return nil, err
	}
	var err error
	str := func(key string) string {
		if err != nil {
			return ""
		}
		v, ok := spec.Overrides[key]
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
	c := &launchConfig{
		instanceType: str(keyInstanceType),
		imageID:      str(keyImageID),
		keyName:      str(keyKeyName),
		region:       str(keyRegion),
	}
	if err != nil {
		return nil, err
	}
	if c.imageID == "" {
		c.imageID = spec.Image
	}
	p := spec.Placement
	c.placement = p
	if p == nil {
		return c, nil
	}
	c.template, c.templateVer = p.Template, p.TemplateVersion
	c.subnetID, c.profile, c.publicIP = p.Network, p.IdentityProfile, p.PublicIP
	c.secGroups = p.Firewalls

	if c.template != "" && !templateIDRe.MatchString(c.template) &&
		!templateNameRe.MatchString(c.template) {
		return nil, fmt.Errorf("invalid launch template %q: want a name or an lt-… id", c.template)
	}
	if c.templateVer != "" && !templateVerRe.MatchString(c.templateVer) {
		return nil, fmt.Errorf("placement.template_version %q: want $Default, $Latest or a version number", c.templateVer)
	}
	if c.subnetID != "" && !subnetRe.MatchString(c.subnetID) {
		return nil, fmt.Errorf("placement.network %q: want subnet-…", c.subnetID)
	}
	for _, g := range c.secGroups {
		if !sgRe.MatchString(g) {
			return nil, fmt.Errorf("placement.firewalls %q: want sg-…", g)
		}
	}
	return c, nil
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
	if c.publicIP != nil {
		// The CLI folds this with --subnet-id/--security-group-ids
		// into network interface 0 (verified with aws-cli 2.43).
		if *c.publicIP {
			args = append(args, "--associate-public-ip-address")
		} else {
			args = append(args, "--no-associate-public-ip-address")
		}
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
// the instance and its volumes. Pod's own labels are always present
// (user keys under the reserved prefix are rejected by validation).
func (c *launchConfig) tagSpecs(name string) string {
	merged := c.placement.AllLabels(name)
	tags := make([]awsTag, 0, len(merged))
	for _, k := range poddomain.SortedKeys(merged) {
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
