# Taking a location out of service for a while, and returning it.
#
# Derived from:
#   - docs/docs/adr/0052-location-out-of-service.md: Active -> UnderMaintenance
#     with a recorded period (reason REPAIR|CLEANING|DAMAGE|INSPECTION|OTHER,
#     since, optional expectedBackAt strictly after now), back to Active on
#     return; decommission is legal from both and clears the period; a row
#     stored UnderMaintenance with no period reads as reason OTHER, start
#     unknown
#   - docs/docs/adr/0005-one-way-decommission.md: decommission stays one-way
#   - apis/openapi.yaml POST /locations/{locationCode}/out-of-service-periods
#     and POST /locations/{locationCode}/returns-to-service (200 with the
#     location; 409 already-out-of-service / not-out-of-service /
#     already-decommissioned; 422 unknown-out-of-service-reason /
#     expected-back-not-after-now)
#   - apis/asyncapi.yaml LocationSlotTakenOutOfService,
#     LocationSlotReturnedToService
#   - docs/docs/adr/0053-announce-slots-stored-under-maintenance.md: a slot
#     stored UnderMaintenance with no period gets reason OTHER since the
#     announcement and one LocationSlotTakenOutOfService, once

Feature: Taking a location out of service and returning it
  As a warehouse mapper
  I want to close a location for a repair, a cleaning or an inspection
  So that it takes no work for a while without being retired for good

  Background:
    Given an empty warehouse map
    And a LocationType "PalletRack" with capacity 1000 kg and 2 m3
    And a registered Site "WH1"
    And a registered Zone "STOR"/"AMB" in Site "WH1" with temperature class "Ambient"
    And a registered Aisle "A07" in Zone "WH1-STOR-AMB" with sequence hint 7
    And bays "01" of Aisle "A07" in Zone "WH1-STOR-AMB" each have a LocationSlot of type "PalletRack"

  @bdd
  Scenario Outline: A location is taken out of service for each reason
    When a POST request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A/out-of-service-periods" with the JSON body {"reason":"<reason>"}
    Then the response status is 200
    And the response field "status" is "UnderMaintenance"
    And the response field "outOfService.reason" is "<reason>"
    And the response has the field "outOfService.since"
    And the response has no field "outOfService.expectedBackAt"
    And exactly 1 "LocationSlotTakenOutOfService" domain event is published
    And the last "LocationSlotTakenOutOfService" domain event has the field "reason" equal to "<reason>"

    Examples:
      | reason     |
      | REPAIR     |
      | CLEANING   |
      | DAMAGE     |
      | INSPECTION |
      | OTHER      |

  @bdd
  Scenario: The expected return is recorded and read back
    When a POST request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A/out-of-service-periods" with the JSON body {"reason":"DAMAGE","expectedBackAt":"2026-08-24T09:00:00Z"}
    Then the response status is 200
    And the response field "outOfService.expectedBackAt" is "2026-08-24T09:00:00Z"
    When a GET request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A"
    Then the response field "status" is "UnderMaintenance"
    And the response field "outOfService.reason" is "DAMAGE"
    And the response field "outOfService.expectedBackAt" is "2026-08-24T09:00:00Z"

  @bdd
  Scenario: A location out of service returns to service
    Given the LocationSlot "WH1-STOR-AMB-A07-01-01-A" has been taken out of service for "REPAIR"
    When a POST request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A/returns-to-service"
    Then the response status is 200
    And the response field "status" is "Active"
    And the response has no field "outOfService"
    And exactly 1 "LocationSlotReturnedToService" domain event is published
    And the last "LocationSlotReturnedToService" domain event has the field "reason" equal to "REPAIR"

  @bdd
  Scenario: Decommissioning a location out of service clears the period and stays one-way
    Given the LocationSlot "WH1-STOR-AMB-A07-01-01-A" has been taken out of service for "DAMAGE"
    When I decommission the LocationSlot "WH1-STOR-AMB-A07-01-01-A"
    Then the response status is 204
    And exactly 0 "LocationSlotReturnedToService" domain events are published
    When a GET request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A"
    Then the response field "status" is "Decommissioned"
    And the response has no field "outOfService"
    When a POST request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A/returns-to-service"
    Then the response status is 409
    And the problem detail type is "already-decommissioned"

  @bdd
  Scenario: An Active location cannot be returned to service
    When a POST request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A/returns-to-service"
    Then the response status is 409
    And the problem detail type is "not-out-of-service"
    And exactly 0 "LocationSlotReturnedToService" domain events are published

  @bdd
  Scenario: A location already out of service cannot be taken out again
    Given the LocationSlot "WH1-STOR-AMB-A07-01-01-A" has been taken out of service for "CLEANING"
    When a POST request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A/out-of-service-periods" with the JSON body {"reason":"REPAIR"}
    Then the response status is 409
    And the problem detail type is "already-out-of-service"
    And exactly 1 "LocationSlotTakenOutOfService" domain event is published

  @bdd
  Scenario: A decommissioned location cannot be taken out of service
    Given I decommission the LocationSlot "WH1-STOR-AMB-A07-01-01-A"
    When a POST request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A/out-of-service-periods" with the JSON body {"reason":"REPAIR"}
    Then the response status is 409
    And the problem detail type is "already-decommissioned"
    And exactly 0 "LocationSlotTakenOutOfService" domain events are published

  @bdd
  Scenario Outline: An invalid request to take a location out of service is refused
    When a POST request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A/out-of-service-periods" with the JSON body <body>
    Then the response status is 422
    And the problem detail type is "<type>"
    And exactly 0 "LocationSlotTakenOutOfService" domain events are published

    Examples:
      | body                                                      | type                          |
      | {"reason":"BROKEN"}                                       | unknown-out-of-service-reason |
      | {}                                                        | unknown-out-of-service-reason |
      | {"reason":"REPAIR","expectedBackAt":"2026-08-22T09:00:00Z"} | expected-back-not-after-now   |

  @bdd
  Scenario: A location stored under maintenance with no period returns to service
    Given the LocationSlot "WH1-STOR-AMB-A07-01-01-A" is under maintenance
    When a GET request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A"
    Then the response field "status" is "UnderMaintenance"
    And the response field "outOfService.reason" is "OTHER"
    And the response has no field "outOfService.since"
    When a POST request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A/returns-to-service"
    Then the response status is 200
    And the response field "status" is "Active"
    And the last "LocationSlotReturnedToService" domain event has the field "reason" equal to "OTHER"
    And the last "LocationSlotReturnedToService" domain event has no field "outOfServiceSince"

  @bdd
  Scenario: A slot stored under maintenance without a period is announced once
    Given the LocationSlot "WH1-STOR-AMB-A07-01-01-A" is under maintenance
    When the slots stored under maintenance without a period are announced
    Then exactly 1 "LocationSlotTakenOutOfService" domain event is published
    And the last "LocationSlotTakenOutOfService" domain event has the field "reason" equal to "OTHER"
    And the last "LocationSlotTakenOutOfService" domain event has the field "locationCode" equal to "WH1-STOR-AMB-A07-01-01-A"
    When a GET request is sent to "/locations/WH1-STOR-AMB-A07-01-01-A"
    Then the response field "status" is "UnderMaintenance"
    And the response field "outOfService.reason" is "OTHER"
    And the response field "outOfService.since" is "2026-08-22T09:00:00Z"
    When the slots stored under maintenance without a period are announced
    Then exactly 1 "LocationSlotTakenOutOfService" domain event is published
