# Declaring how the levels of an aisle are reached: a default access class and
# a class per level.
#
# Derived from:
#   - apis/openapi.yaml PUT /zones/{zoneId}/aisles/{aisleCode}/access-profile:
#     declares the whole profile of an existing aisle; an empty body object
#     clears it; the aisle must exist (404) and must not be Decommissioned
#     (409); a class outside FLOOR, STEP, LIFT_LOW, LIFT_HIGH, VNA is 422
#     unknown-access-class and a level key outside [A-Z0-9]+ (or more than 64
#     levels) is 422 invalid-level-access; publishes AisleAccessProfileDeclared
#     on both topics only when the profile changes
#   - docs/docs/adr/0054-aisle-access-profile.md: an aisle that never declared
#     a profile reads exactly as before; nothing is enforced here.

Feature: Declaring an aisle's access profile
  As a warehouse mapper
  I want to say what it takes to reach each level of an aisle
  So that a task planner can tell a floor pick from one on a high rack

  Background:
    Given an empty warehouse map
    And a registered Site "WH1"
    And a registered Zone "STOR"/"AMB" in Site "WH1" with temperature class "Ambient"
    And a registered Aisle "A07" in Zone "WH1-STOR-AMB" with sequence hint 7

  @bdd
  Scenario: An aisle that never declared a profile reads exactly as before
    When a GET request is sent to "/zones/WH1-STOR-AMB/aisles/A07"
    Then the response status is 200
    And the response has no field "accessClass"
    And the response has no field "levelAccess"

  @bdd
  Scenario: Declaring a profile echoes the aisle and announces the profile
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"LIFT_LOW","levelAccess":{"01":"FLOOR","06":"LIFT_HIGH"}}
    Then the response status is 200
    And the response field "aisleId" is "WH1-STOR-AMB-A07"
    And the response field "accessClass" is "LIFT_LOW"
    And the response field "levelAccess.01" is "FLOOR"
    And the response field "levelAccess.06" is "LIFT_HIGH"
    And exactly 1 "AisleAccessProfileDeclared" domain event is published
    And the last "AisleAccessProfileDeclared" domain event has the field "eventType" equal to "com.warehouse.wms.facility-layout.aisle.AisleAccessProfileDeclared"
    And the last "AisleAccessProfileDeclared" domain event has the field "aisleId" equal to "WH1-STOR-AMB-A07"
    And the last "AisleAccessProfileDeclared" domain event has the field "zoneId" equal to "WH1-STOR-AMB"
    And the last "AisleAccessProfileDeclared" domain event has the field "siteCode" equal to "WH1"
    And the last "AisleAccessProfileDeclared" domain event has the field "accessClass" equal to "LIFT_LOW"
    And the last "AisleAccessProfileDeclared" domain event has the level access "01" equal to "FLOOR"
    And the last "AisleAccessProfileDeclared" domain event has the level access "06" equal to "LIFT_HIGH"

  @bdd
  Scenario: The declared profile is visible when the aisle is read back
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"VNA","levelAccess":{"02":"STEP"}} has been accepted
    When a GET request is sent to "/zones/WH1-STOR-AMB/aisles/A07"
    Then the response status is 200
    And the response field "accessClass" is "VNA"
    And the response field "levelAccess.02" is "STEP"

  @bdd
  Scenario: Declaring the same profile again changes nothing and publishes nothing
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"LIFT_LOW","levelAccess":{"01":"FLOOR","06":"LIFT_HIGH"}} has been accepted
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"levelAccess":{"06":"LIFT_HIGH","01":"FLOOR"},"accessClass":"LIFT_LOW"}
    Then the response status is 200
    And the response field "accessClass" is "LIFT_LOW"
    And exactly 1 "AisleAccessProfileDeclared" domain event is published

  @bdd
  Scenario: A new declaration replaces the whole profile
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"LIFT_LOW","levelAccess":{"01":"FLOOR"}} has been accepted
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"levelAccess":{"03":"VNA"}}
    Then the response status is 200
    And the response has no field "accessClass"
    And the response field "levelAccess.03" is "VNA"
    And the response has no field "levelAccess.01"
    And exactly 2 "AisleAccessProfileDeclared" domain events are published

  @bdd
  Scenario: An empty body object clears the profile and the clear is announced
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"LIFT_LOW","levelAccess":{"06":"LIFT_HIGH"}} has been accepted
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {}
    Then the response status is 200
    And the response has no field "accessClass"
    And the response has no field "levelAccess"
    And exactly 2 "AisleAccessProfileDeclared" domain events are published
    And the last "AisleAccessProfileDeclared" domain event has no field "accessClass"
    And the last "AisleAccessProfileDeclared" domain event has no field "levelAccess"
    When a GET request is sent to "/zones/WH1-STOR-AMB/aisles/A07"
    Then the response has no field "accessClass"
    And the response has no field "levelAccess"

  @bdd
  Scenario: Clearing an aisle that has no profile publishes nothing
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {}
    Then the response status is 200
    And exactly 0 "AisleAccessProfileDeclared" domain events are published

  @bdd
  Scenario Outline: Only FLOOR, STEP, LIFT_LOW, LIFT_HIGH and VNA are access classes
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body <body>
    Then the response status is 422
    And the problem detail type is "unknown-access-class"
    And exactly 0 "AisleAccessProfileDeclared" domain events are published

    Examples:
      | body                                  |
      | {"accessClass":"CRANE"}               |
      | {"accessClass":"lift_low"}            |
      | {"levelAccess":{"01":"CRANE"}}        |
      | {"levelAccess":{"01":""}}             |

  @bdd
  Scenario Outline: A level key is the level segment of a location code
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body <body>
    Then the response status is 422
    And the problem detail type is "invalid-level-access"
    And exactly 0 "AisleAccessProfileDeclared" domain events are published

    Examples:
      | body                              |
      | {"levelAccess":{"a1":"STEP"}}     |
      | {"levelAccess":{"":"STEP"}}       |
      | {"levelAccess":{"1-2":"STEP"}}    |

  @bdd
  Scenario: A refused declaration leaves the stored profile as it was
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"LIFT_LOW"} has been accepted
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"VNA","levelAccess":{"x":"STEP"}}
    Then the response status is 422
    When a GET request is sent to "/zones/WH1-STOR-AMB/aisles/A07"
    Then the response field "accessClass" is "LIFT_LOW"
    And exactly 1 "AisleAccessProfileDeclared" domain event is published

  @bdd
  Scenario: A property the contract does not describe is ignored, as on every other route
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"extra":"VNA","accessClass":"STEP"}
    Then the response status is 200
    And the response field "accessClass" is "STEP"
    And exactly 1 "AisleAccessProfileDeclared" domain event is published
    And the last "AisleAccessProfileDeclared" domain event has the field "accessClass" equal to "STEP"

  @bdd
  Scenario: An unreadable body is refused before the command
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass": "STEP"
    Then the response status is 400
    And the problem detail type is "malformed-request-body"
    And exactly 0 "AisleAccessProfileDeclared" domain events are published

  @bdd
  Scenario: A profile for an aisle that does not exist is not found
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/Z99/access-profile" with the JSON body {"accessClass":"STEP"}
    Then the response status is 404
    And the problem detail type is "aisle-not-found"
    And exactly 0 "AisleAccessProfileDeclared" domain events are published

  @bdd
  Scenario: A decommissioned aisle refuses a profile
    Given the Aisle "WH1-STOR-AMB-A07" has been decommissioned
    When a PUT request is sent to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"STEP"}
    Then the response status is 409
    And the problem detail type is "already-decommissioned"
    And exactly 0 "AisleAccessProfileDeclared" domain events are published
