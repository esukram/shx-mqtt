# SHX MQTT

Connects a SOLARier SHX heating controller (firmware 1.30, connected over
RS232) to Home Assistant via MQTT.

The app adds the **SHX** device with its entities to Home Assistant through MQTT
discovery: temperatures, switches/contacts, room dials, variable outputs in
percent, and on/off outputs. It updates the values every 30 seconds (or 15). By
default it only reads from the controller; outputs listed in `controls` can be
switched (Auto/On/Off) from Home Assistant, and your own names can be set with
`labels`. The app recovers by itself after outages of the SHX, the serial port,
or the MQTT broker.
