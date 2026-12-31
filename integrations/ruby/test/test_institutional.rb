# frozen_string_literal: true

require "minitest/autorun"
require_relative "../lib/docufank/institutional"

class InstitutionalTest < Minitest::Test
  include Docufank::Institutional

  def test_money_uses_integer_minor_units
    money = Money.new(currency: "IDR", minor_units: 125_000)
    assert_equal 125_000, money.minor_units
    assert_raises(InvalidRequest) { Money.new(currency: "IDR", minor_units: 1.5) }
  end

  def test_sandbox_endpoint_requires_exact_allowlisted_https_host
    endpoint = SandboxEndpoint.new(url: "https://sandbox.bank.example/api", allowed_hosts: ["sandbox.bank.example"])
    assert_equal "sandbox.bank.example", endpoint.uri.host
    assert_raises(SandboxOnly) do
      SandboxEndpoint.new(url: "https://bank.example/api", allowed_hosts: ["sandbox.bank.example"])
    end
    assert_raises(SandboxOnly) do
      SandboxEndpoint.new(url: "http://sandbox.bank.example/api", allowed_hosts: ["sandbox.bank.example"])
    end
  end
end
