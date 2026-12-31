# frozen_string_literal: true

require "uri"

module Docufank
  module Institutional
    class Error < StandardError; end
    class InvalidRequest < Error; end
    class SandboxOnly < Error; end

    Money = Data.define(:currency, :minor_units) do
      def initialize(currency:, minor_units:)
        code = String(currency)
        unless minor_units.is_a?(Integer) && minor_units.positive?
          raise InvalidRequest, "minor_units must be a positive integer"
        end
        raise InvalidRequest, "currency must be uppercase ISO alpha code" unless /\A[A-Z]{3}\z/.match?(code)
        super(currency: code.freeze, minor_units: minor_units)
      rescue ArgumentError, TypeError
        raise InvalidRequest, "invalid money value"
      end
    end

    PaymentIntent = Data.define(:participant_id, :rail, :money, :idempotency_key, :reference) do
      def initialize(participant_id:, rail:, money:, idempotency_key:, reference:)
        participant = String(participant_id)
        rail_name = String(rail)
        key = String(idempotency_key)
        ref = String(reference)
        raise InvalidRequest, "invalid participant ID" unless /\A[a-zA-Z0-9._:-]{1,64}\z/.match?(participant)
        raise InvalidRequest, "unsupported rail" unless %w[BI_FAST BI_RTGS OTHER].include?(rail_name)
        raise InvalidRequest, "invalid idempotency key" unless /\A[a-zA-Z0-9._:-]{16,128}\z/.match?(key)
        raise InvalidRequest, "invalid reference" unless ref.bytesize.between?(1, 128)
        raise InvalidRequest, "money must be a Money value" unless money.is_a?(Money)
        super(
          participant_id: participant.freeze,
          rail: rail_name.freeze,
          money: money,
          idempotency_key: key.freeze,
          reference: ref.freeze
        )
      end
    end

    # Validates exact host allowlists and HTTPS. It does not send requests.
    # Production URLs are intentionally rejected by this sandbox client.
    class SandboxEndpoint
      def initialize(url:, allowed_hosts:)
        uri = URI.parse(String(url))
        hosts = Array(allowed_hosts).map { |host| String(host).downcase }
        unless uri.is_a?(URI::HTTPS) && uri.host && hosts.include?(uri.host.downcase) &&
               uri.userinfo.nil? && uri.fragment.nil?
          raise SandboxOnly, "endpoint is not an explicitly allowlisted HTTPS sandbox"
        end
        @uri = uri.freeze
      rescue URI::InvalidURIError
        raise SandboxOnly, "invalid sandbox endpoint"
      end

      attr_reader :uri
    end
  end
end
