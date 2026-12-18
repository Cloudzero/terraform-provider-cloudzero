resource "cloudzero_costformation_definition" "environment" {
  namespace  = "platform"
  definition = file("${path.module}/costformation.yaml")
}

resource "cloudzero_costformation_definition" "environment_inline" {
  namespace = "platform-inline"
  definition = yamlencode({
    Dimensions = {
      Environment = {
        Name   = "Environment"
        Source = "Tag:Environment"
        Transforms = [
          {
            Type = "Lower"
          }
        ]
        Rules = [
          {
            Type = "Group"
            Name = "Production"
            Conditions = [
              {
                Contains = ["prod"]
              }
            ]
          },
          {
            Type = "Group"
            Name = "Staging"
            Conditions = [
              {
                Contains = ["stag"]
              }
            ]
          },
          {
            Type = "GroupBy"
          }
        ]
      }
    }
  })
}
