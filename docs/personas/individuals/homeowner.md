# Persona: Homeowner (Household Automation & Research)

**Primary Role:** An individual using `pod` and `ibr` to automate household tasks,
research large purchases, and monitor local services or property values.

---

## Goals

- Automate tedious personal research (e.g., comparing local contractor reviews).
- Monitor price drops for home improvement materials.
- Securely access utility accounts to extract usage data without sharing credentials
  with 3rd party aggregators.
- Use natural language to describe tasks without needing to learn complex coding.

---

## Interaction Pattern

### Price Monitoring

```bash
# Provision a small node for monitoring
pod create home-agent --provider docker --cpu 1 --ram 2

# Run a recurring ibr job to check appliance prices
pod exec home-agent -- ibr "url: https://www.homedepot.com/p/Example-Fridge
instructions:
  - extract the current price
  - if price < 1500, extract 'In Stock' status"
```

### Local Service Research

```bash
# Launch ibr locally but use a pod for stealth/location-specific browsing
pod launch ibr --pod home-agent -- "url: https://www.yelp.com/search?find_desc=Plumbers&find_loc=Austin%2C+TX
instructions:
  - extract the names and ratings of the top 5 plumbers
  - for each plumber, extract their most recent 5-star review"
```

---

## Key Pain Points

- Most "Smart Home" tools are walled gardens or require high technical skill (YAML, Jinja).
- Web scraping sites often block residential IPs; needs a simple way to use a proxy or cloud node.
- Privacy concerns about sharing bank/utility logins with "Free" apps.

---

## Success Metrics

- Able to set up a "Price Drop" alert in under 5 minutes.
- Extracted data is accurate and formatted in a simple table.
- Tasks run reliably in the background without manual intervention.

---

## User Stories

- [[US-0101]](../../stories/US-0101-create-pod.md)
- [[US-0107]](../../stories/US-0107-exec-command.md)
- [[US-0304]](../../stories/US-0304-port-forwarding.md) (for local dashboards)
- [[US-0501]](../../stories/US-0501-agent-chat.md) (to ask questions about home data)

---

## Collaboration with Other Personas

- **Personal Shopper:** Homeowner might delegate complex gift research to a shopper node.
- **Product Engineer:** Homeowner consumes simple "Home Hub" apps built by engineers.
