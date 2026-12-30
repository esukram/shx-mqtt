# SHX MQTT

A Home Assistant app (formerly "add-on") that connects a SOLARier SHX heating
controller to Home Assistant through MQTT.

> **Status:** project scaffold. The app starts and stops, but does not talk to
> the controller or the MQTT broker yet.

## Installation

[![Add repository to Home Assistant](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fesukram%2Fshx-mqtt)

Then install **SHX MQTT** from the app store. See the
[app documentation](shx-mqtt/DOCS.md) for requirements and options.

## Development

The app, including its Go module, lives in [`shx-mqtt/`](shx-mqtt), because
Home Assistant uses that folder as the container build context.

The scripts need only [Podman](https://podman.io). They run the tools in
containers with fixed versions, and CI runs the same scripts.

```sh
scripts/format.sh  # format the Go code
scripts/lint.sh    # check the Go code, the Dockerfile, the app configuration and the changelog
scripts/test.sh    # run the Go tests
podman build -t shx-mqtt shx-mqtt
```

## Release

The versions follow [Semantic Versioning](https://semver.org). The
[changelog](shx-mqtt/CHANGELOG.md) describes each version.

1. In a pull request, set the new `version` in `shx-mqtt/config.yaml` and move
   the entries below `## Unreleased` in `shx-mqtt/CHANGELOG.md` to a new
   `## <version>` heading.
2. Merge it. Home Assistant offers the update to users from this moment, because
   it reads the version from the `main` branch.
3. Push an annotated tag for the merge commit, for example
   `git tag -a v0.1.0 -m v0.1.0 && git push origin v0.1.0`.

The release workflow then creates the GitHub release with the notes from the
changelog.

## License

[MIT](LICENSE)
