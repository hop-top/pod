# Browser Automation & Scraping Jobs

This guide explains how to use `pod` to provision remote compute for high-throughput
browser automation and scraping tasks using `ibr`, Crawlee, or Playwright.

## 1. Provisioning a Scraper Node

Provision a pod with enough RAM for headless browsers (typically 2GB+ per concurrent browser).

```bash
# Provision a DigitalOcean droplet for scraping
pod create scraper-01 --provider digitalocean --cpu 2 --ram 4 --disk 40
```

## 2. Installing Scraper Dependencies

Use `pod exec` to install the required system libraries (for Playwright/Puppeteer)
and runtimes.

```bash
# Install Node.js 20 and browser dependencies
pod exec scraper-01 -- "curl -fsSL https://deb.nodesource.com/setup_20.x | sudo -E bash - && \
  sudo apt-get install -y nodejs libgbm-dev libnss3 libasound2 libatk-bridge2.0-0 libgtk-3-0"
```

## 3. Running `ibr` (Intent Browser Runtime)

### Global Installation

```bash
pod exec scraper-01 -- "npm install -g @hop/ibr"
pod exec scraper-01 -- "ibr browser pull chromium stable"
```

### Running a Remote Job

Pass your natural language intent directly to the pod:

```bash
pod exec scraper-01 -- ibr "url: https://news.ycombinator.com
instructions:
  - extract the top 10 stories and their links"
```

### Hybrid Local-Remote Workflow

If you have a local model served on the pod, you can launch a local `ibr` instance
attached to the remote pod's reasoning endpoint:

```bash
# Serve reasoning model on pod
pod model serve qwen2.5-coder-32b --pod scraper-01

# Launch local ibr attached to remote model
pod launch ibr --pod scraper-01 -- "url: https://example.com instructions: - extract title"
```

## 4. Other Scrapers (Crawlee / Playwright)

### Installation

```bash
pod exec scraper-01 -- "mkdir my-scraper && cd my-scraper && npm init -y && npm install crawlee playwright"
```

### Execution

```bash
pod exec scraper-01 -- "cd my-scraper && node index.js"
```

## 5. Automation with `pod.yaml` (v0.4+)

You can define your scraping environment in a `pod.yaml` file to automate
the setup:

```yaml
name: scraper-template
provider: aws
cpu: 2
ram: 4
image: ami-ubuntu-22.04
# (Planned) Lifecycle hooks for auto-install
hooks:
  post-create:
    - npm install -g @hop/ibr
```
