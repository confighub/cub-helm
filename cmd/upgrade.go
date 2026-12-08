package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/confighub/cub-helm/internal/helmrender"
)

func newUpgradeCmd() *cobra.Command {
	var args struct {
		component       string
		namespace       string
		createNamespace bool
		valuesFiles     []string
		set             []string
		version         string
		repo            string
		includeHooks    bool
		skipCRDs        bool
		kubeVersion     string
		dryRun          bool
	}

	cmd := &cobra.Command{
		Use:   "upgrade <release-name>",
		Short: "Upgrade a Helm release's base units from its HelmSource",
		Long: `Upgrade a Helm release installed with 'cub helm install'.

The release's HelmSource unit is the source of truth: flags patch it first
(--version replaces the chart version constraint; -f/--set replace the stored
values), then the chart is re-rendered from the HelmSource alone and uploaded
into the base space: changed resources are merged into their units, keeping
edits made in ConfigHub unless the chart changed the same field; new resources
get new units; and the units of resources the chart no longer renders are
emptied, not deleted, so they keep their history and return if the resource
does.

With no flags, upgrade is a plain re-render, which is how a hand-edit of the
HelmSource unit is applied.

Changes reach deployments only via 'cub variant promote' (preview with
--dry-run -o mutations).

Examples:
` + "```" + `
  # Upgrade to a new chart version
  cub helm upgrade podinfo --version 6.9.1

  # Change values (replaces the stored values)
  cub helm upgrade podinfo -f values.yaml --set ui.message=hello

  # Re-render after editing the HelmSource unit by hand
  cub helm upgrade podinfo
` + "```" + `
`,
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		PreRunE:       ensureClient,
		RunE: func(cmd *cobra.Command, positional []string) error {
			releaseName := positional[0]

			component := args.component
			if component == "" {
				component = makeSlug(releaseName)
			} else {
				component = makeSlug(component)
			}

			source, err := getSourceSpace(component)
			if err != nil {
				return err
			}

			sourceUnit, err := cub.UnitBySlug(source.SpaceID, makeSlug(releaseName))
			if err != nil {
				return err
			}
			if sourceUnit == nil {
				return fmt.Errorf("release %q is not installed in component %q; run 'cub helm install' first", releaseName, component)
			}
			data, err := cub.GetUnitData(sourceUnit.SpaceID, sourceUnit.UnitID)
			if err != nil {
				return fmt.Errorf("failed to read HelmSource unit %q: %w", sourceUnit.Slug, err)
			}
			src, err := helmrender.ParseHelmSource([]byte(data))
			if err != nil {
				return err
			}

			// Patch the HelmSource from the flags that were given.
			if cmd.Flags().Changed("version") {
				src.Spec.Chart.Version = args.version
			}
			if cmd.Flags().Changed("repo") {
				src.Spec.Chart.Repo = args.repo
			}
			if cmd.Flags().Changed("namespace") {
				src.Spec.Release.Namespace = args.namespace
			}
			if cmd.Flags().Changed("create-namespace") {
				src.Spec.CreateNamespace = args.createNamespace
			}
			if cmd.Flags().Changed("include-hooks") {
				src.Spec.IncludeHooks = args.includeHooks
			}
			if cmd.Flags().Changed("skip-crds") {
				src.Spec.SkipCRDs = args.skipCRDs
			}
			if cmd.Flags().Changed("kube-version") {
				src.Spec.KubeVersion = args.kubeVersion
			}
			if len(args.valuesFiles) > 0 || len(args.set) > 0 {
				values, err := helmrender.MergeValues(args.valuesFiles, args.set)
				if err != nil {
					return err
				}
				src.Spec.Values = values
			}

			return applyHelmSource(src, component, args.dryRun)
		},
	}

	f := cmd.Flags()
	f.StringVar(&args.component, "component", "", "component the release belongs to (defaults to the release name)")
	f.StringVar(&args.namespace, "namespace", "", "change the release namespace")
	f.BoolVar(&args.createNamespace, "create-namespace", false, "change whether a Namespace unit is synthesized")
	f.StringArrayVarP(&args.valuesFiles, "values", "f", []string{}, "specify values in a YAML file (can specify multiple); replaces the stored values")
	f.StringArrayVar(&args.set, "set", []string{}, "set values on the command line; replaces the stored values together with -f")
	f.StringVar(&args.version, "version", "", "change the chart version constraint")
	f.StringVar(&args.repo, "repo", "", "change the chart repository URL")
	f.BoolVar(&args.includeHooks, "include-hooks", false, "change whether helm.sh/hook manifests are kept as plain resources")
	f.BoolVar(&args.skipCRDs, "skip-crds", false, "change whether crds/ directories are skipped")
	f.StringVar(&args.kubeVersion, "kube-version", "", "change the Kubernetes version the chart is rendered for, such as 1.32; a release installed before it was recorded is rendered for, and given, the default ("+helmrender.DefaultKubeVersion+")")
	f.BoolVar(&args.dryRun, "dry-run", false, "report the units the upload would update, create, or empty, and write nothing")
	f.BoolVar(&quiet, "quiet", false, "no per-unit output")

	return cmd
}
