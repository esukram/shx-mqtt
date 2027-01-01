# SHX MQTT

Connects a SOLARier SHX heating controller to Home Assistant via MQTT.

This app is at an early stage: on startup it reads the firmware version and the
two main screen lines from the controller once and publishes the **SHX** device
with its **System name** sensor to Home Assistant through MQTT.
