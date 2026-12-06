package aws

import (
	"context"
	"fmt"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	sestypes "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

var (
	_ apply.Adopter = dynamoDBDriver{}
	_ apply.Adopter = rdsDriver{}
	_ apply.Adopter = route53ZoneDriver{}
	_ apply.Adopter = sesDriver{}
)

func (d dynamoDBDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	table, err := d.describe(ctx, entry.PhysicalName)
	if err != nil || table == nil || table.TableStatus == types.TableStatusDeleting {
		return nil, err
	}
	want := tableWantedOf(optionMap(entry.Spec))
	var problems []string
	if keys := keyDifferences(table, want); len(keys) > 0 {
		problems = append(problems, strings.Join(keys, " and ")+"; DynamoDB cannot change keys in place")
	}
	var changes []string
	if table.BillingModeSummary == nil || table.BillingModeSummary.BillingMode != types.BillingModePayPerRequest {
		changes = append(changes, "billing is not on-demand")
	}
	if awssdk.ToBool(table.DeletionProtectionEnabled) == want.allowDestroy {
		changes = append(changes, fmt.Sprintf("deletion protection is %s (config: %s)", onOff(want.allowDestroy), onOff(!want.allowDestroy)))
	}
	if table.TableStatus == types.TableStatusArchived || table.TableStatus == types.TableStatusInaccessibleEncryptionCredentials {
		problems = append(problems, fmt.Sprintf("it is %s and cannot be used", table.TableStatus))
	}
	status, attribute, err := d.ttlOf(ctx, entry.PhysicalName)
	if err != nil {
		return nil, err
	}
	on := status == types.TimeToLiveStatusEnabled || status == types.TimeToLiveStatusEnabling
	switch {
	case on && want.ttlAttribute != "" && attribute != want.ttlAttribute:
		problems = append(problems, fmt.Sprintf("TTL is on %s (config: on %s); AWS allows one TTL change per hour, so apply refuses to switch it", attribute, want.ttlAttribute))
	case !on && status == types.TimeToLiveStatusDisabling && want.ttlAttribute != "":
		problems = append(problems, fmt.Sprintf("TTL is being disabled (config: on %s); apply refuses until AWS allows another change", want.ttlAttribute))
	case on && want.ttlAttribute == "", !on && want.ttlAttribute != "":
		changes = append(changes, fmt.Sprintf("TTL is %s (config: %s)", ttlText(on, attribute), ttlText(want.ttlAttribute != "", want.ttlAttribute)))
	}
	if len(changes) > 0 {
		problems = append(problems, strings.Join(changes, "; ")+"; apply will change it")
	}
	outputs := tableOutputs(table)
	if len(problems) > 0 {
		return differing(entry.PhysicalName, outputs, fmt.Sprintf(`table "%s": %s`, entry.PhysicalName, strings.Join(problems, "; "))), nil
	}
	return &apply.Adopted{Outputs: outputs, Spec: withoutAllowDestroy(entry.Spec)}, nil
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func ttlText(on bool, attribute string) string {
	if !on {
		return "off"
	}
	return "on " + attribute
}

func (d rdsDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	id := entry.PhysicalName
	db, err := d.find(ctx, id)
	if err != nil || db == nil || awssdk.ToString(db.DBInstanceStatus) == "deleting" {
		return nil, err
	}
	options := optionMap(entry.Spec)
	want := rdsWantedOf(options)
	network, err := d.c.networkOf(ctx, networkOptions(options))
	if err != nil {
		return nil, err
	}
	if network == nil {
		return nil, fmt.Errorf(`Database "%s" has no network; this is a bug in the generated config`, entry.Name)
	}
	problems := rdsDifferences(db, want, network)
	if class := awssdk.ToString(db.DBInstanceClass); class != want.class {
		problems = append(problems, fmt.Sprintf("its class is %s (config: %s)", class, want.class))
	}
	if awssdk.ToBool(db.DeletionProtection) == want.allowDestroy {
		problems = append(problems, fmt.Sprintf("deletion protection is %s (config: %s)", onOff(want.allowDestroy), onOff(!want.allowDestroy)))
	}
	if status := awssdk.ToString(db.DBInstanceStatus); rdsFailedStates[status] {
		problems = append(problems, fmt.Sprintf("it ended up %s; apply cannot use it until it is fixed or deleted", status))
	} else if status != "available" {
		problems = append(problems, fmt.Sprintf("it is %s; apply will wait for it", status))
	}
	outputs := rdsOutputs(id, db, network)
	if len(problems) > 0 {
		return differing(id, outputs, fmt.Sprintf(`database "%s": %s; apply will change the size and protection but not the engine or network`, id, strings.Join(problems, "; "))), nil
	}
	return &apply.Adopted{Outputs: outputs, Spec: withoutAllowDestroy(entry.Spec)}, nil
}

func (d route53ZoneDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	name := strings.TrimSuffix(entry.PhysicalName, ".")
	id, err := d.findPublic(ctx, name)
	if err != nil || id == "" {
		return nil, err
	}
	got, err := d.c.route53().GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: &id})
	if err != nil {
		return nil, err
	}
	return &apply.Adopted{Outputs: zoneOutputs(id, got.DelegationSet), Spec: withoutAllowDestroy(entry.Spec)}, nil
}

func (d sesDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	spec := parseSESSpec(entry.Spec, d.c.region)
	if spec.Domain == "" || strings.HasPrefix(spec.Domain, "*.") {
		return nil, fmt.Errorf(`Mailer "%s" needs a plain domain; a wildcard cannot send mail`, entry.Name)
	}
	found, err := d.get(ctx, spec.Region, spec.Domain)
	if err != nil || found == nil {
		return nil, err
	}
	tokens := dkimTokensOf(found)
	dkim := sestypes.DkimStatus("")
	if found.DkimAttributes != nil {
		dkim = found.DkimAttributes.Status
	}
	verified := found.VerifiedForSendingStatus && dkim == sestypes.DkimStatusSuccess
	var problems []string
	if len(tokens) == 0 {
		problems = append(problems, "it has no Easy DKIM tokens")
	}
	if from := spec.mailFromDomain(); from != "" && (found.MailFromAttributes == nil || awssdk.ToString(found.MailFromAttributes.MailFromDomain) != from) {
		problems = append(problems, "its mail-from domain is not "+from)
	}
	if !verified && spec.DNSProvider != "" {
		problems = append(problems, "SES has not verified it yet")
	}
	outputs := sesOutputs(spec, tokens, verified)
	if len(problems) > 0 {
		return differing(entry.PhysicalName, outputs, fmt.Sprintf(`mail identity "%s": %s; apply will fix what it can`, spec.Domain, strings.Join(problems, "; "))), nil
	}
	return &apply.Adopted{Outputs: outputs, Spec: withoutAllowDestroy(entry.Spec)}, nil
}
