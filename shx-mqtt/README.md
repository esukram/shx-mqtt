# SHX MQTT

Connects a SOLARier SHX heating controller to Home Assistant via MQTT.

This app is in early development. Every 30 seconds, it polls the controller's
inputs and outputs (such as temperatures, switches, and pumps) and publishes
them over MQTT as read-only entities of the **SHX** device in Home Assistant.
