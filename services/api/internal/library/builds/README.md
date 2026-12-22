# Saved builds

The model may place these builds whole with a `template` part of a plan. Each build is a `.litematic` with one
region, the selection tight around it, the door facing south. `library.json` describes them:

- `name`: what the model writes in the plan, lowercase with dashes.
- `description`: one sentence for the model.
- `tags`: words to find the build by, in English and Russian. Avoid general words like "tower" if the build is a
  special kind of it, or the model gets it for every tower.
- `materials`: blocks that may be replaced, without `minecraft:`. Stairs are replaced only by stairs.
- `repeat`: the slice that may be copied to make the build longer or higher. `from` and `to` are inclusive and
  counted from the smallest corner along `axis`, `max` is how many copies may be added.
- `sample`: a stand-in drawn from a plan in `samples_test.go`, not made by a person.

Builds are embedded into the API and `plan-blocks` when they are built. `go test ./internal/plan ./internal/library`
checks that every build is read and stands on the ground.
