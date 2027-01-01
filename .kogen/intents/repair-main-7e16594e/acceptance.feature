Feature: The Review replay check runs on a host with an installed Kogen

  Scenario: TestQuintReplay takes Node and Quint from the installed Kogen
    Given repair-main-7e16594e: an installed Kogen on PATH whose recorded Node logs every run
    When repair-main-7e16594e: TestQuintReplay runs without KOGEN_NODE and KOGEN_QUINT
    Then repair-main-7e16594e: TestQuintReplay passes
    And repair-main-7e16594e: the installed Kogen's Node ran its Quint tool
    And repair-main-7e16594e: TestQuintReplay fails when no kogen is on PATH either
