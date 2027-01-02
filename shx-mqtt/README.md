# SHX MQTT

Connects a SOLARier SHX heating controller to Home Assistant via MQTT.

This app is in early development. Every 30 seconds (or 15, if you choose so),
it polls the controller's inputs and outputs (such as temperatures, switches,
and pumps) and publishes them over MQTT as entities of the **SHX** device in
Home Assistant. It can also control listed switch inputs and outputs.
