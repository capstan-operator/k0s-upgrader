// Package v1alpha1 declares the k0s.capstan-operator.github.io/v1alpha1 API types of the operator.
package v1alpha1

import "k8s.io/apimachinery/pkg/runtime/schema"

var GroupVersion = schema.GroupVersion{Group: "k0s.capstan-operator.github.io", Version: "v1alpha1"}

const VersionPattern = `^v\d+\.\d+\.\d+\+k0s\.\d+$`

const StartPattern = `^([01][0-9]|2[0-3]):[0-5][0-9]$`
