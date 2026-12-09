# 16. Renumber PR migrations after upstream

Move the deposit receipt, invoice, audit, invoice-total, and PDF migrations from 0175–0179 to 0177–0181, preserving their order and matching rollback files. Update manifests, tests, and migration references. Upstream uses 0175 and 0176; those migrations must be included when merging the target branch.

This renumbering assumes the original PR migration filenames have not been applied to persistent environments. Environments that already applied them require tracker and schema reconciliation before deployment.
