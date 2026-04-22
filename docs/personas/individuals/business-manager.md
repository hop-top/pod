# Persona: Business Manager (Market Intel & Ops)

**Primary Role:** A non-technical manager who needs to gather market intelligence,
monitor competitor pricing, and automate lead generation workflows.

---

## Goals

- Monitor competitor websites for new product launches or price changes.
- Automatically scrape LinkedIn or industry directories for new leads based on
  specific criteria.
- Summarize daily news from industry-specific portals.
- Generate weekly reports on market trends without manual copy-pasting.

---

## Interaction Pattern

### Competitor Intelligence

```bash
# Deploy a cloud node for scraping
pod create biz-intel --provider aws --cpu 2 --ram 4

# Run ibr to compare pricing
pod exec biz-intel -- ibr "url: https://competitor.com/pricing
instructions:
  - extract the names and monthly costs of all subscription tiers
  - navigate to https://my-company.com/pricing
  - compare the two and list 3 key differences"
```

### Lead Generation

```bash
# Launch ibr with existing LinkedIn cookies
pod launch ibr --pod biz-intel --cookies chrome -- "url: https://www.linkedin.com/search/results/people/?keywords=CTO&origin=SWITCH_SEARCH_VERTICAL
instructions:
  - repeatedly:
      - extract the name, title, and profile link of every person in the list
      - click 'Next' if found"
```

---

## Key Pain Points

- Hiring a developer for simple scraping scripts is slow and expensive.
- Competitors block standard data-center IPs; needs a rotating cloud provider
  strategy.
- Data comes in unstructured formats (HTML) and needs to be normalized for
  CRM import.

---

## Success Metrics

- Able to generate a lead list of 100+ prospects in < 15 minutes.
- Automated daily briefings reach their inbox by 8:00 AM.
- Competitor price changes are detected within 4 hours.

---

## User Stories

- [[US-0101]](../../stories/US-0101-create-pod.md)
- [[US-0107]](../../stories/US-0107-exec-command.md)
- [[US-0118]](../../stories/US-0118-env-sync.md) (to push API keys for CRMs)
- [[US-0301]](../../stories/US-0301-file-sync-push.md) (to push lists of target URLs)

---

## Collaboration with Other Personas

- **Infrastructure Specialist:** Manager requests "hardened" pods from the
  specialist to bypass advanced bot detection.
- **Product Engineer:** Manager provides the engineer with market data to
  inform the product roadmap.
