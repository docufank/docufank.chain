//! Exact multi-currency primitives. No floating-point amounts or implicit FX.

use core::fmt;

#[derive(Clone, Copy, Debug, Eq, PartialEq, Ord, PartialOrd, Hash)]
pub struct CurrencyCode([u8; 3]);

impl CurrencyCode {
    pub fn parse(value: &str) -> Result<Self, MoneyError> {
        let bytes = value.as_bytes();
        if bytes.len() != 3 || !bytes.iter().all(u8::is_ascii_uppercase) {
            return Err(MoneyError::InvalidCurrency);
        }
        Ok(Self([bytes[0], bytes[1], bytes[2]]))
    }

    pub const fn as_bytes(&self) -> &[u8; 3] {
        &self.0
    }

    /// ISO 4217 exponent is explicit reference data, not a universal 2.
    pub fn exponent(&self) -> Result<u8, MoneyError> {
        match &self.0 {
            b"JPY" | b"KRW" | b"IDR" => Ok(0),
            b"USD" | b"EUR" | b"GBP" | b"SGD" | b"AUD" | b"CAD" => Ok(2),
            b"KWD" | b"BHD" | b"OMR" => Ok(3),
            _ => Err(MoneyError::UnsupportedCurrency),
        }
    }
}

impl fmt::Display for CurrencyCode {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "{}",
            core::str::from_utf8(&self.0).map_err(|_| fmt::Error)?
        )
    }
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct Money {
    currency: CurrencyCode,
    minor_units: i128,
}

impl Money {
    pub fn new(currency: CurrencyCode, minor_units: i128) -> Result<Self, MoneyError> {
        currency.exponent()?;
        Ok(Self {
            currency,
            minor_units,
        })
    }

    pub const fn currency(self) -> CurrencyCode {
        self.currency
    }

    pub const fn minor_units(self) -> i128 {
        self.minor_units
    }

    pub fn checked_add(self, other: Self) -> Result<Self, MoneyError> {
        if self.currency != other.currency {
            return Err(MoneyError::CurrencyMismatch);
        }
        let minor_units = self
            .minor_units
            .checked_add(other.minor_units)
            .ok_or(MoneyError::Overflow)?;
        Ok(Self {
            currency: self.currency,
            minor_units,
        })
    }

    pub fn checked_sub(self, other: Self) -> Result<Self, MoneyError> {
        if self.currency != other.currency {
            return Err(MoneyError::CurrencyMismatch);
        }
        let minor_units = self
            .minor_units
            .checked_sub(other.minor_units)
            .ok_or(MoneyError::Overflow)?;
        Ok(Self {
            currency: self.currency,
            minor_units,
        })
    }
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum MoneyError {
    InvalidCurrency,
    UnsupportedCurrency,
    CurrencyMismatch,
    Overflow,
}

impl fmt::Display for MoneyError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{:?}", self)
    }
}

impl std::error::Error for MoneyError {}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn preserves_zero_two_and_three_decimal_currencies() {
        assert_eq!(CurrencyCode::parse("IDR").unwrap().exponent().unwrap(), 0);
        assert_eq!(CurrencyCode::parse("USD").unwrap().exponent().unwrap(), 2);
        assert_eq!(CurrencyCode::parse("KWD").unwrap().exponent().unwrap(), 3);
    }

    #[test]
    fn rejects_cross_currency_arithmetic() {
        let idr = Money::new(CurrencyCode::parse("IDR").unwrap(), 100).unwrap();
        let usd = Money::new(CurrencyCode::parse("USD").unwrap(), 100).unwrap();
        assert_eq!(idr.checked_add(usd), Err(MoneyError::CurrencyMismatch));
    }

    #[test]
    fn detects_integer_overflow() {
        let value = Money::new(CurrencyCode::parse("USD").unwrap(), i128::MAX).unwrap();
        let one = Money::new(CurrencyCode::parse("USD").unwrap(), 1).unwrap();
        assert_eq!(value.checked_add(one), Err(MoneyError::Overflow));
    }

    #[test]
    fn rejects_unknown_currency_instead_of_guessing_precision() {
        assert_eq!(
            CurrencyCode::parse("XYZ").unwrap().exponent(),
            Err(MoneyError::UnsupportedCurrency)
        );
    }
}
