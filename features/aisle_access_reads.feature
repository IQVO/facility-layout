# Reading the access profile back on every surface that shows an aisle or a
# location: the aisle reads, the site layout, the zone grid and the location
# classification.
#
# Derived from:
#   - apis/openapi.yaml: the schemas Aisle, AisleLayout and GridColumn carry
#     the optional accessClass and levelAccess; LocationClassification
#     carries the optional resolved accessClass. All are omitted when the
#     aisle declares nothing, so an aisle without a profile reads as before.
#   - docs/docs/adr/0054-aisle-access-profile.md: the class of a location is
#     levelAccess[level] ?? accessClass; FLOOR is reported when declared.

Feature: Reading an aisle's access profile
  As a task planner or a floor client
  I want every read of an aisle or a location to show how it is reached
  So that I resolve a location code without a second request

  Background:
    Given an empty warehouse map
    And a LocationType "PalletRack" with capacity 1200 kg and 2.4 m3
    And a registered Site "WH1"
    And a registered Zone "STOR"/"AMB" in Site "WH1" with temperature class "Ambient"
    And a registered Aisle "A07" in Zone "WH1-STOR-AMB" with sequence hint 7
    And a registered Aisle "A09" in Zone "WH1-STOR-AMB" with sequence hint 9
    And a registered LocationSlot "WH1-STOR-AMB-A07-03-01-A" of type "PalletRack"
    And a registered LocationSlot "WH1-STOR-AMB-A07-03-02-A" of type "PalletRack"
    And a registered LocationSlot "WH1-STOR-AMB-A07-03-06-A" of type "PalletRack"
    And a registered LocationSlot "WH1-STOR-AMB-A09-01-01-A" of type "PalletRack"

  @bdd
  Scenario: The classification of a location whose aisle declared nothing reads as before
    When I request the classification of LocationSlot "WH1-STOR-AMB-A07-03-02-A"
    Then the response status is 200
    And the response field "hazmat" is false
    And the response field "temperatureClass" is "Ambient"
    And the response has no field "accessClass"

  @bdd
  Scenario Outline: The classification resolves the class of the slot's level
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"LIFT_LOW","levelAccess":{"01":"FLOOR","06":"LIFT_HIGH"}} has been accepted
    When I request the classification of LocationSlot "<location>"
    Then the response status is 200
    And the response field "accessClass" is "<class>"
    And the response field "temperatureClass" is "Ambient"

    Examples:
      | location                 | class     |
      | WH1-STOR-AMB-A07-03-01-A | FLOOR     |
      | WH1-STOR-AMB-A07-03-02-A | LIFT_LOW  |
      | WH1-STOR-AMB-A07-03-06-A | LIFT_HIGH |

  @bdd
  Scenario: A neighbouring aisle's profile does not reach this location
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"VNA"} has been accepted
    When I request the classification of LocationSlot "WH1-STOR-AMB-A09-01-01-A"
    Then the response status is 200
    And the response has no field "accessClass"

  @bdd
  Scenario: A profile that names other levels says nothing about this one
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"levelAccess":{"06":"LIFT_HIGH"}} has been accepted
    When I request the classification of LocationSlot "WH1-STOR-AMB-A07-03-02-A"
    Then the response status is 200
    And the response has no field "accessClass"

  @bdd
  Scenario: The zone grid shows each column's aisle profile
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"LIFT_LOW","levelAccess":{"06":"LIFT_HIGH"}} has been accepted
    When I request the grid of Zone "WH1-STOR-AMB"
    Then the response status is 200
    And the response field "columns.0.aisleCode" is "A07"
    And the response field "columns.0.accessClass" is "LIFT_LOW"
    And the response field "columns.0.levelAccess.06" is "LIFT_HIGH"
    And the response field "columns.1.aisleCode" is "A09"
    And the response has no field "columns.1.accessClass"
    And the response has no field "columns.1.levelAccess"

  @bdd
  Scenario: The site layout shows each aisle's profile
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"STEP"} has been accepted
    When I request the layout of Site "WH1"
    Then the response status is 200
    And the response field "zones.0.aisles.0.aisleCode" is "A07"
    And the response field "zones.0.aisles.0.accessClass" is "STEP"
    And the response has no field "zones.0.aisles.1.accessClass"

  @bdd
  Scenario: A cleared profile reads as if it never existed
    Given a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {"accessClass":"VNA"} has been accepted
    And a PUT to "/zones/WH1-STOR-AMB/aisles/A07/access-profile" with the JSON body {} has been accepted
    When I request the grid of Zone "WH1-STOR-AMB"
    Then the response status is 200
    And the response has no field "columns.0.accessClass"
    When I request the classification of LocationSlot "WH1-STOR-AMB-A07-03-02-A"
    Then the response has no field "accessClass"
