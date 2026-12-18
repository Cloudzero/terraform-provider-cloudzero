# Import the default CostFormation definition (empty namespace)
terraform import cloudzero_costformation_definition.default ""

# Import a namespaced CostFormation definition
terraform import cloudzero_costformation_definition.environment platform
