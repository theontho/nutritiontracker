package service

import (
	"fmt"
	"strings"

	"github.com/theontho/nutritiontracker/internal/repo"
)

// WeightToGrams maps weight unit names to gram multipliers.
var WeightToGrams = map[string]float64{
	"g":  1.0,
	"kg": 1000.0,
	"mg": 0.001,
	"oz": 28.3495,
	"lb": 453.592,
}

// VolumeToML maps volume unit names to milliliter multipliers.
var VolumeToML = map[string]float64{
	"ml":    1.0,
	"l":     1000.0,
	"cup":   236.588,
	"tbsp":  14.787,
	"tsp":   4.929,
	"fl_oz": 29.574,
}

// PortionUnits are food-specific units that require serving_quantity and serving_unit.
var PortionUnits = map[string]bool{
	"serving":  true,
	"servings": true,
	"piece":    true,
	"slice":    true,
}

// ConversionResult is the converted weight in grams and whether an approximate density assumption was used.
type ConversionResult struct {
	Grams       float64
	Approximate bool
}

// ConvertToGrams converts an amount in the given unit to grams using optional food density and serving metadata.
func ConvertToGrams(
	amount float64,
	unit string,
	densityGPerML *float64,
	servingQuantity *float64,
	servingUnit *string,
) (ConversionResult, error) {
	return convertToGramsDepth(amount, unit, densityGPerML, servingQuantity, servingUnit, 0)
}

func convertToGramsDepth(
	amount float64,
	unit string,
	densityGPerML *float64,
	servingQuantity *float64,
	servingUnit *string,
	depth int,
) (ConversionResult, error) {
	normUnit := strings.ToLower(strings.TrimSpace(unit))

	if factor, ok := WeightToGrams[normUnit]; ok {
		return ConversionResult{Grams: amount * factor, Approximate: false}, nil
	}

	if mlFactor, ok := VolumeToML[normUnit]; ok {
		ml := amount * mlFactor
		if densityGPerML != nil {
			return ConversionResult{Grams: ml * (*densityGPerML), Approximate: false}, nil
		}
		return ConversionResult{Grams: ml * 1.0, Approximate: true}, nil
	}

	if PortionUnits[normUnit] {
		if depth > 0 || servingQuantity == nil || servingUnit == nil {
			return ConversionResult{}, repo.Validation(
				fmt.Sprintf("Cannot convert '%s' without serving_quantity and serving_unit on the food", normUnit),
			)
		}
		perServing, err := convertToGramsDepth(*servingQuantity, *servingUnit, densityGPerML, nil, nil, depth+1)
		if err != nil {
			return ConversionResult{}, err
		}
		return ConversionResult{
			Grams:       amount * perServing.Grams,
			Approximate: perServing.Approximate,
		}, nil
	}

	return ConversionResult{}, repo.Validation(fmt.Sprintf("Unsupported unit: '%s'", normUnit))
}
