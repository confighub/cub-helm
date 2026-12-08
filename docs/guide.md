# Using Helm Charts with ConfigHub

`cub helm` installs a Helm chart as a ConfigHub [component](https://docs.confighub.com/background/entities/component/). The chart is rendered on your machine and the rendered output becomes the component's [base](https://docs.confighub.com/background/concepts/base/) — the shared configuration that [deployments](https://docs.confighub.com/background/concepts/variant/) are created from. From there you work with the chart's output the ConfigHub way: full revision history, review before release, and changes that flow from the base out to each place the component runs.

`cub helm` is distributed as a ConfigHub CLI plugin. Install it once with:

```bash
cub plugin install confighub/cub-helm
```

## How it works

`cub helm install` renders the chart client-side, the same way `helm template` does — no Tiller, no Helm server, no cluster contact. What you see in ConfigHub is exactly the rendered Kubernetes YAML.

Because rendering never reaches a cluster, charts that depend on cluster access are out of scope: the `lookup` template function returns nothing, `.Capabilities` reflects Helm's defaults and the Kubernetes version you give rather than a real cluster, and lifecycle hooks are dropped (see [Hooks and limitations](#hooks-and-limitations)). Simple, hook-free application charts — which is most of them — render fully. If a chart depends on those cluster-side behaviors for correctness, use a different delivery path.

## Install a chart

```bash
cub helm install <release-name> <chart-ref>
```

The chart reference may be an `oci://` reference, a local chart directory, or a chart name resolved against `--repo`. For example:

```bash
cub helm install podinfo oci://ghcr.io/stefanprodan/charts/podinfo --version 6.9.0
```

This creates the `podinfo` component, if it does not exist yet, and two [spaces](https://docs.confighub.com/background/entities/space/):

- `<component>-base` — the base: the rendered [units](https://docs.confighub.com/background/entities/unit/), one per resource. It is a variant of the component, which it names in its `ComponentID`, with the `Variant` label `base`. It has no [target](https://docs.confighub.com/background/entities/target/); it exists to create deployments from.
- `<component>-helm` — the record of where the base came from: a `HelmSource` unit per release, holding the chart reference, version, and values. Upgrades regenerate the base from this record. It is found by its name and is not a variant of the component, since there is nothing in it to promote or release.

The component defaults to the release name; pass `--component` to install into a named component (see [Multiple charts in one component](#multiple-charts-in-one-component)).

### What gets created

The component's variants are the spaces that name it. List them, or draw them as a tree:

```bash
cub space list --component podinfo
cub component tree podinfo
```

The rendered chart is uploaded into the base, which holds one unit per resource:

```bash
cub unit list --space podinfo-base
```

A workload's unit is named after the workload, and any other resource's unit after its name and kind, so podinfo's Deployment and Service, both named `podinfo`, become the units `podinfo` and `podinfo-service`. A leading `<component>-` is dropped from the name, so Helm's usual `<release>-<name>` names read as their short form when the release and the component share a name. Installed as release `web`, podinfo names both resources `web-podinfo`:

| Resource | Unit slug |
| --- | --- |
| Deployment `web-podinfo` | `podinfo` |
| Service `web-podinfo` | `podinfo-service` |
| CustomResourceDefinition `widgets.example.com` | `widgets.example.com-crd` |

Each unit is ordinary Kubernetes YAML. It records the chart template it came from in its `UploadFile` annotation, such as `podinfo/templates/deployment.yaml`, and carries labels (`HelmChart`, `HelmRelease`, chart version, app version) tracing it back to the chart. Inspect one:

```bash
cub unit data --space podinfo-base podinfo
```

## Values

Supply values with `--values`/`-f` files and `--set` overrides, exactly as with Helm. Later files override earlier ones, and `--set` overrides files:

```bash
cub helm install myapp bitnami/nginx \
  --repo https://charts.bitnami.com/bitnami \
  --values base-values.yaml \
  --values prod-values.yaml \
  --set replicaCount=5
```

The resolved values are stored in the `HelmSource` unit. They are the source of truth for upgrades — you never re-supply them on the command line unless you mean to change them.

## Namespaces

Specifying the namespace and creating the Namespace resource are separate concerns, as they are in Helm itself.

The chart is rendered into its release namespace, `--namespace`, which defaults to the release name. The base carries that real namespace rather than a placeholder: charts write `.Release.Namespace` into places that `set-namespace` cannot rewrite, such as ConfigMap data, command-line flags, and webhook service references, so a namespace substituted after rendering would be missed in some of them. The namespace is recorded in the base's `Namespace` label.

Resources the chart places in other namespaces, such as a RoleBinding in `kube-system`, stay in the same base with their namespaces as rendered.

`--create-namespace` synthesizes a Namespace unit for the release namespace, mirroring `helm install --create-namespace`. It is skipped automatically when the chart already renders its own Namespace, so you never get a duplicate, and for a namespace every cluster already has (`default`, `kube-node-lease`, `kube-public`, `kube-system`). Without it, the namespace is assumed to be managed elsewhere, and the install output lists the references to it that nothing in the chart provides.

## CRDs

CRDs shipped in a chart's `crds/` directory become units like any other resource, named `<name>-crd`. `--skip-crds` omits them, mirroring `helm install --skip-crds`; it does not affect CRDs emitted from `templates/`.

## Hooks and limitations

Client-side rendering emits `helm.sh/hook`-annotated manifests as if they were plain resources, but without Helm's lifecycle they would simply sit in the cluster. `cub helm` drops hook manifests by default and reports what it dropped:

```
Dropped hook manifest: Job db-init (helm.sh/hook: pre-install) from mychart/templates/hook.yaml
```

`--include-hooks` keeps them as plain resources for the occasional chart where the hook objects are harmless or wanted. There is no way to run Helm's hook lifecycle from ConfigHub — that is a deliberate consequence of rendering without a cluster.

The same boundary applies to `lookup` (returns empty) and `.Capabilities.APIVersions` (Helm's defaults). A chart that relies on any of these for correct output is out of scope for `cub helm`.

### Kubernetes version

Charts choose ports, flags and API versions by `.Capabilities.KubeVersion`. kube-prometheus-stack, for one, scrapes the scheduler and controller manager on their secure ports only from Kubernetes 1.22. With no cluster to ask, `cub helm` renders for the version `--kube-version` gives, as `helm template --kube-version` does; without it, for the version `helm template` uses by default, that of the Kubernetes libraries it is built with. Give your clusters' version:

```bash
cub helm install kps kube-prometheus-stack --repo https://prometheus-community.github.io/helm-charts \
  --namespace monitoring --kube-version 1.32
```

The version is recorded in the `HelmSource` as `spec.kubeVersion`, so every upgrade renders for the same version, whatever version of `cub helm` runs it, until `cub helm upgrade --kube-version` changes it. A release installed before the version was recorded is rendered for the default on its next upgrade, which records it.

## Create a deployment

The base is not deployed directly. A deployment is a [variant](https://docs.confighub.com/background/concepts/variant/) of the component, created from the base and pointed at a target:

```bash
cub variant create dev podinfo/base \
    --target dev-cluster/oci
```

A variant is named `<component>/<variant>`, so this creates `podinfo/dev`, stored in the space `podinfo-dev`. `--target` makes it a deployment of that target: its units are released to it. Nothing runs until you publish a [Release](https://docs.confighub.com/background/entities/release/), an immutable bundle of the deployment's configuration that the GitOps operator in the cluster, Argo CD or Flux, pulls:

```bash
cub release publish podinfo/dev
```

The deployment runs in the base's namespace. `cub variant create --namespace` can move it to another, but it rewrites only resource namespaces and the references to them that it knows, not the places a chart may also have written `.Release.Namespace`. To run a chart in another namespace, install it under another component with that `--namespace`. See [Creating and managing variants](https://docs.confighub.com/guide/variants/) for the full workflow, including promotion and release.

## Customize

Do not edit the units in the base directly to customize a single environment — the base is shared by every deployment. Instead:

- To change chart values or the chart version for everyone, run `cub helm upgrade` (below). The change lands in the base and flows to deployments through promotion.
- To change how the rendered configuration behaves for everyone, edit the base units — with `cub unit edit` or a [function](https://docs.confighub.com/guide/functions/) — then promote.
- To change one deployment only, edit that deployment's units, with `--guard Override=Upstream` to keep the value: the [`Override` guard](https://docs.confighub.com/guide/variants/#protecting-a-variants-own-values) marks the paths the change writes as the deployment's own, so a later promotion from the base leaves them alone and reports the base's change to them as a conflict. Without it, a later change the base makes to the same field overwrites the edit.

```bash
cub function set --variant podinfo/dev --resource Deployment/podinfo \
    --guard Override=Upstream set-replicas 3
```

Changes reach deployments only when you promote, and go live only when you release:

```bash
cub variant promote podinfo/dev --dry-run -o mutations   # preview
cub variant promote podinfo/dev
cub release publish podinfo/dev
```

## Upgrade

`cub helm upgrade` targets the base, not the deployments. Flags patch the stored `HelmSource` first, then the chart is re-rendered from that record alone — you do not repeat the chart reference or the values:

```bash
# Upgrade to a new chart version
cub helm upgrade podinfo --version 6.9.1

# Change values (replaces the stored values)
cub helm upgrade podinfo --set ui.message=hello

# Render for a newer Kubernetes, after upgrading the clusters
cub helm upgrade podinfo --kube-version 1.33

# Re-render after editing the HelmSource unit by hand
cub helm upgrade podinfo
```

The re-rendered chart is uploaded into the base. A resource that changed is merged into its unit, so an edit made to the base in ConfigHub is kept unless the chart changed the same field. A new resource gets a new unit. A resource the chart no longer renders has its unit emptied, not deleted: the unit keeps its history and links, the next release withdraws the object, and the unit is filled again if the resource returns. Preview an upgrade with `--dry-run`. The change stops at the base; promote it into each deployment and release it when you are ready:

```bash
cub variant promote podinfo/dev
cub release publish podinfo/dev
```

Because the base and its deployments are versioned units, every upgrade is a reviewable revision. You can diff before promoting. A unit's first revision is empty and the install wrote the second, so this shows everything the upgrades changed since the install:

```bash
cub unit diff podinfo --space podinfo-base --from 2
```

## Multiple charts in one component

A component can be built from more than one chart. Install additional releases into the same component with `--component`:

```bash
cub helm install podinfo oci://ghcr.io/stefanprodan/charts/podinfo --version 6.9.0
cub helm install --component podinfo --namespace podinfo \
    pg oci://registry-1.docker.io/bitnamicharts/postgresql
```

Each release's units are named from its own resources, which charts usually name after the release (`pg-postgresql`). When two releases do render a resource with the same name, such as a CRD both charts ship, the later one's unit gets a numbered slug, and the install warns that both units define the same object, so you can decide which release should own it. Each release owns the units it wrote, so upgrading one release never updates or empties another's.

## Preview without installing

`cub helm template` renders a chart and shows what `cub helm install` would do with it: the units it would create, and on a component that already has the release, those it would update or empty. It writes nothing, and takes the same flags as install; it is the same as `cub helm install --dry-run`. The server decides the units, so it needs a server connection.

```bash
cub helm template podinfo oci://ghcr.io/stefanprodan/charts/podinfo --version 6.9.0
```

To see the rendered YAML itself, use `helm template`.

## Troubleshooting

Chart not found. For a chart name resolved against a repository, make sure the repository is reachable and the name and version are correct:

```bash
cub helm install myapp myrepo/mychart --repo https://example.com/charts --version 1.2.3
```

`oci://` references and local chart directories are resolved directly.

Missing resources after install. If a resource you expected is absent, it was likely a dropped hook manifest — check the install output for `Dropped hook manifest` lines, and pass `--include-hooks` if you want those objects kept as plain resources. If a resource renders only when the chart talks to a cluster (via `lookup` or `.Capabilities`), it will not appear; such charts are out of scope.

## Summary

`cub helm` brings the Helm ecosystem into the component/variant model: a chart is rendered client-side into a component's base, deployments are created from that base with `cub variant create`, chart upgrades flow from the base to each deployment through `cub variant promote`, and `cub release publish` makes each deployment's configuration live. You get Helm's charts and values together with ConfigHub's revision history, review, and safe promotion — as long as the chart renders without a cluster.
