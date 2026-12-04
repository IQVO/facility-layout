# Declaring who may work in a zone: PEDESTRIAN, ROBOT_ONLY or SHARED.
#
# Derived from:
#   - apis/openapi.yaml PUT /zones/{zoneId}/traffic-mode: declares the mode on
#     an existing zone; the zone must exist (404), must not be Decommissioned
#     (409) and the value must be PEDESTRIAN, ROBOT_ONLY or SHARED (422);
#     publishes ZoneTrafficModeDeclared on both topics
#   - docs/docs/adr/0049-zone-traffic-mode.md: a zone is always registered
#     PEDESTRIAN and its mode is declared after; a read omits the field while
#     the zone is PEDESTRIAN. None of this is a safety function.

Feature: Declaring a zone's traffic mode
  As a warehouse mapper
  I want to say whether a zone is for people, for robots or for both
  So that a route planner can tell a walker's zone from a robot's

  Background:
    Given an empty warehouse map
    And a registered Site "WH1"
    And a registered Zone "STOR"/"AMB" in Site "WH1" with temperature class "Ambient"

  @bdd
  Scenario: A zone without a declared mode is a pedestrian zone
    When a GET request is sent to "/zones/WH1-STOR-AMB"
    Then the response status is 200
    And the response has no field "trafficMode"

  @bdd
  Scenario: Declaring a mode echoes it and announces it with the previous mode
    When a PUT request is sent to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body {"trafficMode":"ROBOT_ONLY"}
    Then the response status is 200
    And the response field "zoneId" is "WH1-STOR-AMB"
    And the response field "trafficMode" is "ROBOT_ONLY"
    And exactly 1 "ZoneTrafficModeDeclared" domain event is published
    And the last "ZoneTrafficModeDeclared" domain event has the field "eventType" equal to "com.warehouse.wms.facility-layout.zone.ZoneTrafficModeDeclared"
    And the last "ZoneTrafficModeDeclared" domain event has the field "zoneId" equal to "WH1-STOR-AMB"
    And the last "ZoneTrafficModeDeclared" domain event has the field "siteCode" equal to "WH1"
    And the last "ZoneTrafficModeDeclared" domain event has the field "previousTrafficMode" equal to "PEDESTRIAN"
    And the last "ZoneTrafficModeDeclared" domain event has the field "trafficMode" equal to "ROBOT_ONLY"

  @bdd
  Scenario: The declared mode is visible when the zone and its travel graph are read back
    Given a PUT to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body {"trafficMode":"SHARED"} has been accepted
    When a GET request is sent to "/zones/WH1-STOR-AMB"
    Then the response status is 200
    And the response field "trafficMode" is "SHARED"
    When a GET request is sent to "/zones/WH1-STOR-AMB/travel-graph"
    Then the response status is 200
    And the response field "trafficMode" is "SHARED"

  @bdd
  Scenario: Declaring the current mode again changes nothing and publishes nothing
    Given a PUT to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body {"trafficMode":"ROBOT_ONLY"} has been accepted
    When a PUT request is sent to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body {"trafficMode":"ROBOT_ONLY"}
    Then the response status is 200
    And the response field "trafficMode" is "ROBOT_ONLY"
    And exactly 1 "ZoneTrafficModeDeclared" domain event is published

  @bdd
  Scenario: The mode can be changed back to pedestrian and the read omits it again
    Given a PUT to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body {"trafficMode":"ROBOT_ONLY"} has been accepted
    When a PUT request is sent to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body {"trafficMode":"PEDESTRIAN"}
    Then the response status is 200
    And the response has no field "trafficMode"
    And exactly 2 "ZoneTrafficModeDeclared" domain events are published
    And the last "ZoneTrafficModeDeclared" domain event has the field "previousTrafficMode" equal to "ROBOT_ONLY"
    And the last "ZoneTrafficModeDeclared" domain event has the field "trafficMode" equal to "PEDESTRIAN"

  @bdd
  Scenario Outline: Only PEDESTRIAN, ROBOT_ONLY and SHARED are traffic modes
    When a PUT request is sent to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body <body>
    Then the response status is 422
    And the problem detail type is "unknown-traffic-mode"
    And exactly 0 "ZoneTrafficModeDeclared" domain events are published

    Examples:
      | body                         |
      | {"trafficMode":"TRUCK"}     |
      | {"trafficMode":"robot_only"} |
      | {"trafficMode":""}          |
      | {}                           |

  @bdd
  Scenario: A property the contract does not describe is ignored, as on every other route
    When a PUT request is sent to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body {"extra":"PEDESTRIAN","trafficMode":"ROBOT_ONLY"}
    Then the response status is 200
    And the response field "trafficMode" is "ROBOT_ONLY"
    And exactly 1 "ZoneTrafficModeDeclared" domain event is published
    And the last "ZoneTrafficModeDeclared" domain event has the field "trafficMode" equal to "ROBOT_ONLY"

  @bdd
  Scenario: An unreadable body is refused before the command
    When a PUT request is sent to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body {"trafficMode": "ROBOT_ONLY"
    Then the response status is 400
    And the problem detail type is "malformed-request-body"
    And exactly 0 "ZoneTrafficModeDeclared" domain events are published
    When a GET request is sent to "/zones/WH1-STOR-AMB"
    Then the response status is 200
    And the response has no field "trafficMode"

  @bdd
  Scenario: A mode for a zone that does not exist is not found
    When a PUT request is sent to "/zones/WH1-STOR-NOPE/traffic-mode" with the JSON body {"trafficMode":"ROBOT_ONLY"}
    Then the response status is 404
    And the problem detail type is "zone-not-found"
    And exactly 0 "ZoneTrafficModeDeclared" domain events are published

  @bdd
  Scenario: A decommissioned zone refuses a traffic mode
    Given the Zone "WH1-STOR-AMB" has been decommissioned
    When a PUT request is sent to "/zones/WH1-STOR-AMB/traffic-mode" with the JSON body {"trafficMode":"ROBOT_ONLY"}
    Then the response status is 409
    And the problem detail type is "already-decommissioned"
    And exactly 0 "ZoneTrafficModeDeclared" domain events are published
