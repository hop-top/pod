# Persona: Personal Shopper (Arbitrage & Sourcing)

**Primary Role:** An expert shopper who manages high-volume sourcing, price
monitoring across 50+ retailers, and hard-to-find inventory tracking.

---

## Goals

- Monitor dozens of retailers simultaneously for "Back in Stock" notifications.
- Compare prices across multiple international regions using location-specific pods.
- Automate the extraction of shipping costs and delivery times.
- Maintain a persistent "Cart" across sessions using inherited cookies.

---

## Interaction Pattern

### Global Price Comparison

```bash
# Provision nodes in different regions
pod create shopper-us --provider aws --cpu 1 --ram 2 --zone us-east-1
pod create shopper-eu --provider hetzner --cpu 1 --ram 2 --location fsn1

# Compare global prices using ibr
pod exec shopper-us -- ibr "url: https://amazon.com/dp/B0CXBB82YP instructions: - extract price"
pod exec shopper-eu -- ibr "url: https://amazon.de/dp/B0CXBB82YP instructions: - extract price"
```

### Inventory Sniping

```bash
# Provision a local docker container for low-latency checks
pod create sniper-node --provider docker --cpu 2 --ram 4

# Run a tight loop with ibr to detect stock
pod exec sniper-node -- ibr "url: https://example-store.com/rare-item
instructions:
  - repeatedly:
      - extract 'Out of Stock' status
      - if status == 'In Stock', click 'Add to Cart' and notify me
      - wait 5 seconds"
```

---

## Key Pain Points

- Anti-bot measures (Cloudflare, Akamai) frequently block high-frequency checks.
- Managing multiple retailer logins without triggering "Suspicious Activity" alerts.
- Need to keep "Cart" state alive across different pods.

---

## Success Metrics

- Successfully sourced 3+ "hard-to-find" items per month.
- Average price savings of 15% through global arbitrage.
- Zero manual browser refreshes needed for inventory tracking.

---

## User Stories

- [[US-0101]](../../stories/US-0101-create-pod.md)
- [[US-0107]](../../stories/US-0107-exec-command.md)
- [[US-0119]](../../stories/US-0119-vllm-passthrough.md) (to use tiny models for cheap status checks)
- [[US-0304]](../../stories/US-0304-port-forwarding.md) (to view the remote browser window)

---

## Collaboration with Other Personas

- **Homeowner:** Shopper sources luxury items for the homeowner.
- **Infrastructure Specialist:** Shopper relies on the specialist to
  provide clean, non-flagged residential IPs.
